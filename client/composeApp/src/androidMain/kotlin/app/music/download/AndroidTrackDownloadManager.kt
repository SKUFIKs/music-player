package app.music.download

import android.content.Context
import android.net.Uri
import android.os.SystemClock
import app.music.data.api.AuthorizedHttpClient
import app.music.data.local.DownloadedTrackRecord
import app.music.data.local.DownloadedTracksStore
import app.music.data.local.KeyValueStorage
import app.music.domain.AppLanguage
import app.music.domain.DownloadsState
import app.music.domain.LikedSongsDownloadState
import app.music.domain.LocalDownloadedAudio
import app.music.domain.MusicRepository
import app.music.domain.PROVIDER_YT_MUSIC
import app.music.domain.SettingsRepository
import app.music.domain.Track
import app.music.domain.TrackDownload
import app.music.domain.TrackDownloadManager
import app.music.domain.TrackDownloadStatus
import app.music.domain.downloadKey
import app.music.domain.downloadSourceKey
import app.music.ui.DownloadStrings
import app.music.ui.stringsFor
import java.io.File
import java.io.FileOutputStream
import java.io.IOException
import java.io.RandomAccessFile
import java.security.MessageDigest
import kotlin.random.Random
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.sync.Semaphore
import kotlinx.coroutines.sync.withPermit
import kotlinx.coroutines.withContext
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException
import okhttp3.Call
import okhttp3.Callback
import okhttp3.Request
import okhttp3.Response

/**
 * On-device audio download manager.
 *
 * Files are written into app-private storage and only become visible to the
 * player after the temporary ".part" file is atomically moved and persisted in
 * SQLDelight. The manager itself keeps running while the application process is
 * alive; the user can cancel or remove any download at any time.
 */
class AndroidTrackDownloadManager(
    context: Context,
    private val authorizedHttpClient: AuthorizedHttpClient,
    private val musicRepository: MusicRepository,
    private val settingsRepository: SettingsRepository,
    private val downloadsStore: DownloadedTracksStore,
    private val storage: KeyValueStorage,
    private val ioDispatcher: CoroutineDispatcher = Dispatchers.IO,
) : TrackDownloadManager {

    private val appContext = context.applicationContext
    private val scope = CoroutineScope(SupervisorJob() + ioDispatcher)
    private val downloadsDir = File(appContext.filesDir, DOWNLOADS_DIR_NAME)
    private val concurrency = Semaphore(MAX_CONCURRENT_DOWNLOADS)
    private val lock = Any()
    private val activeJobs = mutableListOf<DownloadHandle>()

    private fun downloadStrings(): DownloadStrings = stringsFor(
        runCatching { settingsRepository.language() }.getOrDefault(AppLanguage.RUSSIAN),
    ).download

    private val initialLikedEnabled = storage.getBoolean(KEY_LIKED_SONGS_ENABLED, false)
    private val _state = MutableStateFlow(
        DownloadsState(
            likedSongs = LikedSongsDownloadState(enabled = initialLikedEnabled),
        ),
    )
    override val state: StateFlow<DownloadsState> = _state.asStateFlow()

    private var collectionSyncJob: Job? = null
    private var likedTrackKeys: Set<String> = emptySet()
    private var collectionGeneration: Long = 0

    private val initializationJob = scope.launch {
        loadPersistedDownloads()
    }

    override fun downloadTrack(track: Track) {
        enqueue(track, fromLiked = false)
    }

    override fun cancelTrackDownload(track: Track) {
        val snapshot = _state.value
        val sourceKey = track.downloadSourceKey
        val requestedKey = track.downloadKey
        val keys = candidateKeys(track, snapshot)
        cancelActiveJobs(track, keys)
        _state.update { current ->
            val tracks = current.tracks.toMutableMap()
            val aliases = current.aliases.toMutableMap()
            keys.forEach { key ->
                val canonical = aliases[key] ?: key
                if (tracks[canonical]?.status != TrackDownloadStatus.DOWNLOADED) {
                    tracks.remove(canonical)
                }
                if (tracks[key]?.status != TrackDownloadStatus.DOWNLOADED) {
                    tracks.remove(key)
                }
                if (tracks[canonical]?.status != TrackDownloadStatus.DOWNLOADED) {
                    aliases.remove(key)
                }
            }
            if (requestedKey != sourceKey && tracks[requestedKey]?.status != TrackDownloadStatus.DOWNLOADED) {
                tracks.remove(requestedKey)
            }
            current.copy(tracks = tracks, aliases = aliases).let(::refreshLikedSummary)
        }
    }

    override fun removeTrackDownload(track: Track) {
        val snapshot = _state.value
        val keys = candidateKeys(track, snapshot)
        cancelActiveJobs(track, keys)

        _state.update { current ->
            var updated = current
            keys.forEach { key ->
                updated = updated.withoutTrack(key)
            }
            current.aliases.forEach { (alias, target) ->
                if (alias == track.downloadSourceKey || alias == track.downloadKey || target in keys) {
                    updated = updated.withoutTrack(target)
                }
            }
            updated.let(::refreshLikedSummary)
        }

        scope.launch {
            val records = buildList {
                track.id?.takeIf(String::isNotBlank)?.let { id ->
                    downloadsStore.selectByTrackId(id)?.let(::add)
                }
                downloadsStore.selectByTrackKey(track.downloadKey)?.let(::add)
                downloadsStore.selectBySourceKey(track.downloadSourceKey)?.let(::add)
                keys.filter { it.startsWith(ID_KEY_PREFIX) }.forEach { key ->
                    downloadsStore.selectByTrackKey(key)?.let(::add)
                }
            }.distinctBy { it.trackKey }
            records.forEach { record ->
                deleteRecordAndFile(record)
                _state.update { current ->
                    current.withoutTrack(record.trackKey).let(::refreshLikedSummary)
                }
            }
        }
    }

    override fun setLikedSongsDownloadEnabled(enabled: Boolean) {
        val generation = ++collectionGeneration
        storage.putBoolean(KEY_LIKED_SONGS_ENABLED, enabled)
        if (enabled) {
            _state.update { current ->
                current.copy(
                    likedSongs = LikedSongsDownloadState(enabled = true),
                )
            }
            syncLikedSongs()
            return
        }

        collectionSyncJob?.cancel()
        collectionSyncJob = null
        likedTrackKeys = emptySet()
        val likedJobs = synchronized(lock) {
            activeJobs.filter { it.fromLiked }
        }
        likedJobs.forEach { it.job.cancel() }
        _state.update { current ->
            current.copy(
                likedSongs = LikedSongsDownloadState(enabled = false),
            )
        }

        scope.launch {
            likedJobs.forEach { it.job.join() }
            if (generation != collectionGeneration) return@launch
            val records = downloadsStore.selectAll().filter { it.fromLikedCollection }
            if (generation != collectionGeneration) return@launch
            records.forEach { record ->
                if (generation != collectionGeneration) return@launch
                deleteRecordAndFile(record)
                _state.update { current ->
                    current.withoutTrack(record.trackKey)
                }
            }
        }
    }

    override fun syncLikedSongs() {
        if (!_state.value.likedSongs.enabled) return
        if (collectionSyncJob?.isActive == true) return
        val generation = collectionGeneration

        collectionSyncJob = scope.launch {
            initializationJob.join()
            _state.update { current ->
                current.copy(
                    likedSongs = current.likedSongs.copy(
                        isSyncing = true,
                        errorMessage = null,
                    ),
                )
            }
            try {
                val likedTracks = musicRepository.allLikedTracks()
                if (generation != collectionGeneration || !_state.value.likedSongs.enabled) {
                    return@launch
                }
                val keys = likedTracks.map { it.downloadKey }.toSet()
                likedTrackKeys = keys

                val storedRecords = downloadsStore.selectAll()
                storedRecords
                    .filter { it.fromLikedCollection && it.trackKey !in keys }
                    .forEach { record ->
                        deleteRecordAndFile(record)
                        _state.update { current ->
                            current.withoutTrack(record.trackKey)
                        }
                    }

                _state.update { current ->
                    current.copy(
                        likedSongs = current.likedSongs.copy(
                            total = likedTracks.size,
                            errorMessage = null,
                        ),
                    ).let(::refreshLikedSummary)
                }

                val remainingRecords = downloadsStore.selectAll()
                val byTrackKey = remainingRecords.associateBy { it.trackKey }
                val bySourceKey = remainingRecords.associateBy { it.sourceKey }
                likedTracks.forEach { track ->
                    val key = track.downloadKey
                    val existingState = _state.value.downloadFor(track)
                    if (existingState?.status == TrackDownloadStatus.DOWNLOADED) return@forEach

                    val stored = byTrackKey[key] ?: bySourceKey[track.downloadSourceKey]
                    if (stored != null) {
                        val file = File(stored.filePath)
                if (isUsableDownloadedFile(file)) {
                            markDownloaded(stored, fromLiked = false, requestedKey = key, sourceKey = track.downloadSourceKey)
                            return@forEach
                        }
                        deleteRecordAndFile(stored)
                    }
                    enqueue(track, fromLiked = true)
                }

                _state.update { current ->
                    current.copy(
                        likedSongs = current.likedSongs.copy(isSyncing = false),
                    ).let(::refreshLikedSummary)
                }
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (error: Throwable) {
                currentCoroutineContext().ensureActive()
                if (generation == collectionGeneration && _state.value.likedSongs.enabled) {
                    _state.update { current ->
                        current.copy(
                            likedSongs = current.likedSongs.copy(
                                isSyncing = false,
                                errorMessage = downloadErrorMessage(error),
                            ),
                        )
                    }
                }
            }
        }
    }

    override suspend fun localAudioFor(track: Track): LocalDownloadedAudio? =
        withContext(ioDispatcher) {
            initializationJob.join()
            val record = findRecord(track) ?: return@withContext null
            val file = File(record.filePath)
            if (!isUsableDownloadedFile(file)) {
                downloadsStore.deleteByTrackKey(record.trackKey)
                _state.update { current ->
                    current.withoutTrack(record.trackKey).let(::refreshLikedSummary)
                }
                if (_state.value.likedSongs.enabled && track.likedAt != null) {
                    enqueue(track, fromLiked = true)
                }
                return@withContext null
            }
            LocalDownloadedAudio(
                uri = Uri.fromFile(file).toString(),
                mimeType = record.mimeType.takeIf(String::isNotBlank),
                track = record.track,
            )
        }

    private fun enqueue(track: Track, fromLiked: Boolean) {
        val sourceKey = track.downloadSourceKey
        val requestedKey = track.downloadKey
        val handle = synchronized(lock) {
            val existing = _state.value.downloadFor(track)
            if (existing?.status == TrackDownloadStatus.DOWNLOADED ||
                existing?.status == TrackDownloadStatus.QUEUED ||
                existing?.status == TrackDownloadStatus.DOWNLOADING
            ) {
                return
            }
            if (activeJobs.any { active ->
                    active.sourceKey == sourceKey ||
                        (track.id != null && active.trackId == track.id)
                }
            ) {
                return
            }

            _state.update { current ->
                current.copy(
                    tracks = current.tracks + (
                        requestedKey to TrackDownload(
                            trackKey = requestedKey,
                            status = TrackDownloadStatus.QUEUED,
                        )
                        ),
                ).let(::refreshLikedSummary)
            }

            val newHandle = DownloadHandle(
                trackId = track.id?.takeIf(String::isNotBlank),
                sourceKey = sourceKey,
                requestedKey = requestedKey,
                fromLiked = fromLiked,
            )
            val job = scope.launch(start = CoroutineStart.LAZY) {
                try {
                    concurrency.withPermit {
                        runDownload(
                            track = track,
                            requestedKey = requestedKey,
                            sourceKey = sourceKey,
                            fromLiked = fromLiked,
                        )
                    }
                } finally {
                    synchronized(lock) {
                        activeJobs.remove(newHandle)
                    }
                    _state.update { current ->
                        val status = current.tracks[requestedKey]?.status
                        if (status == TrackDownloadStatus.QUEUED ||
                            status == TrackDownloadStatus.DOWNLOADING
                        ) {
                            current
                                .clearTransient(requestedKey, sourceKey)
                                .let(::refreshLikedSummary)
                        } else {
                            current
                        }
                    }
                }
            }
            newHandle.job = job
            activeJobs += newHandle
            newHandle
        }
        handle.job.start()
    }

    private suspend fun runDownload(
        track: Track,
        requestedKey: String,
        sourceKey: String,
        fromLiked: Boolean,
    ) {
        var currentKey = requestedKey
        var tempFile: File? = null
        var targetFile: File? = null
        _state.update { current ->
            current.withTrackStatus(currentKey, TrackDownloadStatus.DOWNLOADING)
        }

        try {
            val canonical = resolveCanonicalTrack(track)
            val finalKey = canonical.downloadKey
            val finalSourceKey = canonical.downloadSourceKey
            if (finalKey != currentKey) {
                _state.update { current ->
                    current.moveTrack(
                        fromKey = currentKey,
                        toKey = finalKey,
                        sourceKey = finalSourceKey,
                        status = TrackDownloadStatus.DOWNLOADING,
                    )
                }
                currentKey = finalKey
            }

            val existingRecord = downloadsStore.selectByTrackKey(currentKey)
                ?: downloadsStore.selectBySourceKey(finalSourceKey)
            if (existingRecord != null) {
                val existingFile = File(existingRecord.filePath)
                if (isUsableDownloadedFile(existingFile)) {
                    markDownloaded(
                        record = existingRecord,
                        fromLiked = fromLiked,
                        requestedKey = requestedKey,
                        sourceKey = finalSourceKey,
                    )
                    return
                }
                deleteRecordAndFile(existingRecord)
            }

            val url = streamUrlFor(canonical)
            if (!downloadsDir.exists() && !downloadsDir.mkdirs()) {
                throw IOException(downloadStrings().folderCreateFailed)
            }
            val target = File(downloadsDir, fileNameFor(currentKey))
            targetFile = target
            val part = File(downloadsDir, "${target.name}.part")
            tempFile = part
            if (part.exists()) part.delete()

            val mimeType = downloadToFile(url, part) { downloaded, total ->
                _state.update { current ->
                    current.updateProgress(currentKey, downloaded, total)
                }
            }
            currentCoroutineContext().ensureActive()
            if (!part.exists() || part.length() <= 0L) {
                throw IOException(downloadStrings().emptyFile)
            }
            if (fromLiked && !_state.value.likedSongs.enabled) {
                throw CancellationException("Скачивание любимых треков отменено")
            }
            if (target.exists()) target.delete()
            if (!part.renameTo(target)) {
                part.copyTo(target, overwrite = true)
                part.delete()
            }
            tempFile = null

            currentCoroutineContext().ensureActive()
            val size = target.length()
            val record = DownloadedTrackRecord(
                trackKey = currentKey,
                trackId = canonical.id.orEmpty(),
                sourceKey = finalSourceKey,
                track = canonical,
                filePath = target.absolutePath,
                mimeType = mimeType,
                fileSizeBytes = size,
                downloadedAt = System.currentTimeMillis(),
                fromLikedCollection = fromLiked || existingRecord?.fromLikedCollection == true,
            )
            downloadsStore.upsert(record)
            targetFile = null
            markDownloaded(
                record = record,
                fromLiked = record.fromLikedCollection,
                requestedKey = requestedKey,
                sourceKey = finalSourceKey,
            )
        } catch (error: Throwable) {
            val cancelled = error is CancellationException || !currentCoroutineContext().isActive
            tempFile?.delete()
            if (cancelled) {
                targetFile?.delete()
                _state.update { current ->
                    current
                        .clearTransient(currentKey, requestedKey, sourceKey)
                        .let(::refreshLikedSummary)
                }
                throw error as? CancellationException
                    ?: CancellationException("Загрузка отменена")
            } else {
                targetFile?.delete()
                val message = downloadErrorMessage(error)
                _state.update { current ->
                    val tracks = current.tracks.toMutableMap()
                    if (tracks[requestedKey]?.status != TrackDownloadStatus.DOWNLOADED) {
                        tracks.remove(requestedKey)
                    }
                    tracks[currentKey] = TrackDownload(
                        trackKey = currentKey,
                        status = TrackDownloadStatus.FAILED,
                        errorMessage = message,
                    )
                    current.copy(tracks = tracks).let(::refreshLikedSummary)
                }
            }
        } finally {
            tempFile?.delete()
        }
    }

    private suspend fun resolveCanonicalTrack(track: Track): Track {
        if (!track.id.isNullOrBlank()) return track
        return try {
            musicRepository.resolveAndSync(track)
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (_: Throwable) {
            track
        }
    }

    private fun streamUrlFor(track: Track): String {
        val baseUrl = settingsRepository.serverUrl().trimEnd('/')
        val trackId = track.id?.trim()?.takeIf(String::isNotEmpty)
        if (trackId != null) {
            return "$baseUrl/api/v1/tracks/$trackId/stream"
        }
        val videoId = track.sources
            .firstOrNull {
                it.provider == PROVIDER_YT_MUSIC && it.externalId.isNotBlank()
            }
            ?.externalId
            ?.trim()
        if (!videoId.isNullOrEmpty()) {
            return "$baseUrl/api/v1/stream/$videoId"
        }
        throw IOException(downloadStrings().sourceMissing)
    }

    private suspend fun downloadToFile(
        url: String,
        destination: File,
        onProgress: (downloadedBytes: Long, totalBytes: Long?) -> Unit,
    ): String {
        var offset = 0L
        var totalBytes: Long? = null
        var mimeType: String? = null
        var firstRequest = true

        for (chunkIndex in 0 until MAX_DOWNLOAD_CHUNKS) {
            currentCoroutineContext().ensureActive()
            val rangeHeader = if (firstRequest) null else "bytes=$offset-"
            val chunk = downloadChunkWithRetry(
                url = url,
                rangeHeader = rangeHeader,
                destination = destination,
                expectedOffset = offset,
                onProgress = onProgress,
            )
            if (firstRequest) {
                mimeType = chunk.mimeType
                totalBytes = chunk.totalBytes
            } else if (chunk.totalBytes != null) {
                if (totalBytes != null && chunk.totalBytes != totalBytes) {
                    throw IOException(downloadStrings().sizeChanged)
                }
                totalBytes = chunk.totalBytes
            }
            if (chunk.bytesWritten <= 0L) {
                throw IOException(downloadStrings().emptyChunk)
            }
            offset += chunk.bytesWritten
            firstRequest = false

            if (totalBytes != null) {
                if (offset > totalBytes) {
                    throw IOException(downloadStrings().tooMuchData)
                }
                if (offset == totalBytes) {
                    return mimeType ?: DEFAULT_MIME_TYPE
                }
            } else if (chunk.complete && chunk.contentRangeStart == null) {
                return mimeType ?: DEFAULT_MIME_TYPE
            }
        }
        throw IOException(downloadStrings().finishFailed)
    }

    private suspend fun downloadChunkWithRetry(
        url: String,
        rangeHeader: String?,
        destination: File,
        expectedOffset: Long,
        onProgress: (downloadedBytes: Long, totalBytes: Long?) -> Unit,
    ): DownloadedChunk {
        var currentOffset = expectedOffset
        var currentRangeHeader = rangeHeader
        var accumulated: DownloadedChunk? = null
        var attempt = 1
        while (true) {
            try {
                val chunk = downloadChunk(
                    url = url,
                    rangeHeader = currentRangeHeader,
                    destination = destination,
                    expectedOffset = currentOffset,
                    onProgress = onProgress,
                )
                return mergeDownloadedChunks(accumulated, chunk)
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (partial: PartialDownloadException) {
                val combined = mergeDownloadedChunks(accumulated, partial.chunk)
                accumulated = combined
                currentOffset += partial.chunk.bytesWritten
                val total = combined.totalBytes
                if (total != null && currentOffset == total) {
                    return combined.copy(complete = true)
                }
                if (attempt >= CHUNK_MAX_ATTEMPTS) {
                    if (combined.bytesWritten > 0L) {
                        return combined
                    }
                    throw partial
                }
                attempt++
                currentRangeHeader = "bytes=$currentOffset-"
            } catch (error: Throwable) {
                if (attempt >= CHUNK_MAX_ATTEMPTS || !isRetryableDownloadError(error)) {
                    if (accumulated != null &&
                        accumulated.bytesWritten > 0L &&
                        isRetryableDownloadError(error)
                    ) {
                        return accumulated
                    }
                    throw error
                }
                delay(chunkRetryDelayMs(attempt))
                attempt++
            }
        }
    }

    private fun isRetryableDownloadError(error: Throwable): Boolean = when (error) {
        is DownloadSizeLimitException -> false

        is DownloadHttpException -> isRetryableDownloadStatus(error.statusCode)

        is IOException -> true
        else -> false
    }

    private suspend fun downloadChunk(
        url: String,
        rangeHeader: String?,
        destination: File,
        expectedOffset: Long,
        onProgress: (downloadedBytes: Long, totalBytes: Long?) -> Unit,
    ): DownloadedChunk = suspendCancellableCoroutine { continuation ->
        val requestBuilder = Request.Builder().url(url).get()
        if (rangeHeader != null) {
            requestBuilder.header("Range", rangeHeader)
        }
        // A previous chunk attempt may have written a partial fragment.
        RandomAccessFile(destination, "rw").use { it.setLength(expectedOffset) }
        val call = authorizedHttpClient.client.newCall(requestBuilder.build())
        continuation.invokeOnCancellation {
            call.cancel()
        }
        call.enqueue(
            object : Callback {
                override fun onFailure(call: Call, error: IOException) {
                    if (continuation.isActive) {
                        continuation.resumeWithException(error)
                    }
                }

                override fun onResponse(call: Call, response: Response) {
                    if (continuation.isCancelled) {
                        response.close()
                        return
                    }
                    try {
                        val chunk = response.use { result ->
                            if (!result.isSuccessful) {
                                throw DownloadHttpException(result.code)
                            }
                            val body = result.body
                                ?: throw IOException(downloadStrings().emptyResponse)
                            val contentRange = parseDownloadContentRange(
                                result.header("Content-Range"),
                            )
                            if (expectedOffset > 0L) {
                                if (result.code != 206) {
                                    throw IOException(
                                        downloadStrings().rangeUnsupported,
                                    )
                                }
                                if (contentRange == null ||
                                    contentRange.start != expectedOffset
                                ) {
                                    throw IOException(
                                        downloadStrings().invalidRange,
                                    )
                                }
                            } else if (result.code == 206) {
                                if (contentRange == null || contentRange.start != 0L) {
                                    throw IOException(
                                        downloadStrings().invalidRange,
                                    )
                                }
                            }
                            val total = contentRange?.total
                                ?: if (result.code == 200) {
                                    body.contentLength().takeIf { it > 0 }
                                } else {
                                    null
                                }
                            if (total != null && !isTrackSizeWithinLimit(total)) {
                                throw DownloadSizeLimitException(
                                    downloadStrings().sizeLimitExceeded,
                                )
                            }
                            if (expectedOffset == 0L && total != null) {
                                val usable = downloadsDir.usableSpace
                                if (usable > 0 &&
                                    usable < total + MIN_FREE_SPACE_BYTES
                                ) {
                                    throw IOException(downloadStrings().insufficientSpace)
                                }
                            }
                            val contentType = result.header("Content-Type")
                                ?.substringBefore(';')
                                ?.trim()
                                ?.takeIf(String::isNotEmpty)
                                ?: DEFAULT_MIME_TYPE
                            val buffer = ByteArray(BUFFER_SIZE_BYTES)
                            var written = 0L
                            var lastReport = 0L
                            body.byteStream().use { input ->
                                FileOutputStream(destination, expectedOffset > 0L).use { output ->
                                    while (true) {
                                        if (continuation.isCancelled) {
                                            throw CancellationException("Загрузка отменена")
                                        }
                                        val read = try {
                                            input.read(buffer)
                                        } catch (error: IOException) {
                                            if (continuation.isCancelled || !continuation.isActive) {
                                                throw CancellationException("Загрузка отменена")
                                            }
                                            if (written > 0L) {
                                                onProgress(expectedOffset + written, total)
                                                throw PartialDownloadException(
                                                    cause = error,
                                                    chunk = DownloadedChunk(
                                                        bytesWritten = written,
                                                        contentRangeStart = contentRange?.start,
                                                        totalBytes = total,
                                                        mimeType = contentType,
                                                        complete = false,
                                                    ),
                                                )
                                            }
                                            throw error
                                        }
                                        if (read == -1) break
                                        if (read == 0) continue
                                        output.write(buffer, 0, read)
                                        written += read
                                        val absoluteDownloaded = expectedOffset + written
                                        if (!isTrackSizeWithinLimit(absoluteDownloaded)) {
                                            throw DownloadSizeLimitException(
                                                downloadStrings().sizeLimitExceeded,
                                            )
                                        }
                                        val now = SystemClock.elapsedRealtime()
                                        if (now - lastReport >= PROGRESS_UPDATE_INTERVAL_MS ||
                                            (total != null && absoluteDownloaded >= total)
                                        ) {
                                            lastReport = now
                                            onProgress(absoluteDownloaded, total)
                                        }
                                    }
                                    output.flush()
                                }
                            }
                            onProgress(expectedOffset + written, total)
                            DownloadedChunk(
                                bytesWritten = written,
                                contentRangeStart = contentRange?.start,
                                totalBytes = total,
                                mimeType = contentType,
                            )
                        }
                        if (continuation.isActive) {
                            continuation.resume(chunk)
                        }
                    } catch (error: Throwable) {
                        if (continuation.isActive) {
                            continuation.resumeWithException(error)
                        }
                    }
                }
            },
        )
    }

    private suspend fun loadPersistedDownloads() {
        val records = downloadsStore.selectAll()
        val valid = records.filter { record ->
            val file = File(record.filePath)
            val exists = isUsableDownloadedFile(file)
            if (!exists) {
                downloadsStore.deleteByTrackKey(record.trackKey)
                file.delete()
            }
            exists
        }
        _state.update { current ->
            val tracks = current.tracks.toMutableMap()
            val aliases = current.aliases.toMutableMap()
            valid.forEach { record ->
                val active = tracks[record.trackKey]?.status
                if (active != TrackDownloadStatus.QUEUED &&
                    active != TrackDownloadStatus.DOWNLOADING
                ) {
                    tracks[record.trackKey] = TrackDownload(
                        trackKey = record.trackKey,
                        status = TrackDownloadStatus.DOWNLOADED,
                        bytesDownloaded = record.fileSizeBytes,
                        totalBytes = record.fileSizeBytes,
                    )
                }
                aliases[record.sourceKey] = record.trackKey
            }
            current.copy(tracks = tracks, aliases = aliases)
        }
    }

    private fun markDownloaded(
        record: DownloadedTrackRecord,
        fromLiked: Boolean,
        requestedKey: String,
        sourceKey: String,
    ) {
        val ownedByLiked = fromLiked || record.fromLikedCollection
        if (ownedByLiked != record.fromLikedCollection) {
            downloadsStore.updateLikedOwnership(record.trackKey, ownedByLiked)
        }
        _state.update { current ->
            val tracks = current.tracks.toMutableMap()
            if (requestedKey != record.trackKey &&
                tracks[requestedKey]?.status != TrackDownloadStatus.DOWNLOADED
            ) {
                tracks.remove(requestedKey)
            }
            tracks[record.trackKey] = TrackDownload(
                trackKey = record.trackKey,
                status = TrackDownloadStatus.DOWNLOADED,
                bytesDownloaded = record.fileSizeBytes,
                totalBytes = record.fileSizeBytes,
            )
            val aliases = current.aliases.toMutableMap().apply {
                put(record.sourceKey, record.trackKey)
                put(sourceKey, record.trackKey)
                if (requestedKey != record.trackKey) put(requestedKey, record.trackKey)
            }
            current.copy(tracks = tracks, aliases = aliases).let(::refreshLikedSummary)
        }
    }

    private fun findRecord(track: Track): DownloadedTrackRecord? {
        track.id?.takeIf(String::isNotBlank)?.let { id ->
            downloadsStore.selectByTrackId(id)?.let { return it }
        }
        downloadsStore.selectByTrackKey(track.downloadKey)?.let { return it }
        downloadsStore.selectBySourceKey(track.downloadSourceKey)?.let { return it }
        return null
    }

    private fun candidateKeys(track: Track, snapshot: DownloadsState): Set<String> = buildSet {
        add(track.downloadKey)
        add(track.downloadSourceKey)
        track.id?.takeIf(String::isNotBlank)?.let { add("$ID_KEY_PREFIX$it") }
        snapshot.aliases[track.downloadKey]?.let(::add)
        snapshot.aliases[track.downloadSourceKey]?.let(::add)
        snapshot.tracks.entries
            .firstOrNull { (_, value) -> value.trackKey == track.downloadKey }
            ?.key
            ?.let(::add)
    }

    private fun cancelActiveJobs(track: Track, keys: Set<String>) {
        val matches = synchronized(lock) {
            activeJobs.filter { handle ->
                handle.sourceKey == track.downloadSourceKey ||
                    (track.id != null && handle.trackId == track.id) ||
                    handle.requestedKey in keys
            }
        }
        matches.forEach { it.job.cancel() }
    }

    private fun deleteRecordAndFile(record: DownloadedTrackRecord) {
        File(record.filePath).delete()
        downloadsStore.deleteByTrackKey(record.trackKey)
    }

    private fun isUsableDownloadedFile(file: File): Boolean =
        file.exists() && isUsableDownloadedFileSize(file.length())

    private fun refreshLikedSummary(state: DownloadsState): DownloadsState {
        if (!state.likedSongs.enabled || likedTrackKeys.isEmpty()) return state
        val downloaded = likedTrackKeys.count {
            state.tracks[it]?.status == TrackDownloadStatus.DOWNLOADED
        }
        val pending = likedTrackKeys.count {
            val status = state.tracks[it]?.status
            status == TrackDownloadStatus.QUEUED || status == TrackDownloadStatus.DOWNLOADING
        }
        val failed = likedTrackKeys.count {
            state.tracks[it]?.status == TrackDownloadStatus.FAILED
        }
        return state.copy(
            likedSongs = state.likedSongs.copy(
                total = likedTrackKeys.size,
                downloaded = downloaded,
                pending = pending,
                failed = failed,
            ),
        )
    }

    private fun DownloadsState.withTrackStatus(
        key: String,
        status: TrackDownloadStatus,
    ): DownloadsState {
        val existing = tracks[key] ?: TrackDownload(trackKey = key, status = status)
        return copy(tracks = tracks + (key to existing.copy(status = status, errorMessage = null)))
            .let(::refreshLikedSummary)
    }

    private fun DownloadsState.updateProgress(
        key: String,
        downloaded: Long,
        total: Long?,
    ): DownloadsState {
        val existing = tracks[key] ?: return this
        if (existing.status != TrackDownloadStatus.DOWNLOADING &&
            existing.status != TrackDownloadStatus.QUEUED
        ) {
            return this
        }
        return copy(
            tracks = tracks + (
                key to existing.copy(
                    status = TrackDownloadStatus.DOWNLOADING,
                    bytesDownloaded = downloaded,
                    totalBytes = total ?: existing.totalBytes,
                )
                ),
        )
    }

    private fun DownloadsState.moveTrack(
        fromKey: String,
        toKey: String,
        sourceKey: String,
        status: TrackDownloadStatus,
    ): DownloadsState {
        val tracks = tracks.toMutableMap()
        val previous = tracks.remove(fromKey)
        tracks[toKey] = previous?.copy(
            trackKey = toKey,
            status = status,
            errorMessage = null,
        ) ?: TrackDownload(trackKey = toKey, status = status)
        val aliases = aliases.toMutableMap().apply {
            put(sourceKey, toKey)
            if (fromKey != toKey) put(fromKey, toKey)
        }
        return copy(tracks = tracks, aliases = aliases).let(::refreshLikedSummary)
    }

    private fun DownloadsState.clearTransient(vararg keys: String): DownloadsState {
        val tracks = tracks.toMutableMap()
        val aliases = aliases.toMutableMap()
        keys.forEach { key ->
            val canonical = aliases[key] ?: key
            if (tracks[key]?.status != TrackDownloadStatus.DOWNLOADED) {
                tracks.remove(key)
            }
            if (tracks[canonical]?.status != TrackDownloadStatus.DOWNLOADED) {
                tracks.remove(canonical)
                aliases.remove(key)
            }
        }
        return copy(tracks = tracks, aliases = aliases)
    }

    private fun DownloadsState.withoutTrack(key: String): DownloadsState {
        val target = aliases[key] ?: key
        val nextTracks = tracks.filterKeys { it != key && it != target }
        val nextAliases = aliases.filter { (alias, canonical) ->
            alias != key && alias != target && canonical != target && canonical != key
        }
        return copy(tracks = nextTracks, aliases = nextAliases)
    }

    private fun fileNameFor(trackKey: String): String {
        val digest = MessageDigest.getInstance("SHA-256")
            .digest(trackKey.toByteArray(Charsets.UTF_8))
        val hash = digest.joinToString(separator = "") { byte ->
            (byte.toInt() and 0xff).toString(16).padStart(2, '0')
        }
        return "$hash.audio"
    }

    private fun downloadErrorMessage(error: Throwable): String = when (error) {
        is DownloadSizeMismatchException -> downloadStrings().sizeChanged

        is DownloadHttpException -> when (error.statusCode) {
            401, 403 -> downloadStrings().accessDenied
            404 -> downloadStrings().trackUnavailable
            in 500..599 -> downloadStrings().serverUnavailable
            else -> downloadStrings().serverError(error.statusCode)
        }

        is IOException -> error.message
            ?.takeIf(String::isNotBlank)
            ?.takeUnless { it.contains("Canceled", ignoreCase = true) }
            ?: downloadStrings().checkConnection

        else -> error.message?.takeIf(String::isNotBlank)
            ?: downloadStrings().downloadFailed
    }

    private class DownloadHandle(
        val trackId: String?,
        val sourceKey: String,
        val requestedKey: String,
        val fromLiked: Boolean,
    ) {
        lateinit var job: Job
    }

    private class DownloadHttpException(val statusCode: Int) : IOException("HTTP $statusCode")

    private class DownloadSizeLimitException(message: String) : IOException(message)

    private class PartialDownloadException(
        cause: IOException,
        val chunk: DownloadedChunk,
    ) : IOException(cause.message, cause)

    private companion object {
        const val DOWNLOADS_DIR_NAME = "audio_downloads"
        const val KEY_LIKED_SONGS_ENABLED = "downloads.liked_songs.enabled"
        const val ID_KEY_PREFIX = "id:"
        const val DEFAULT_MIME_TYPE = "audio/mp4"
        const val MAX_CONCURRENT_DOWNLOADS = 4
        const val MAX_DOWNLOAD_CHUNKS = 512
        const val BUFFER_SIZE_BYTES = 64 * 1024
        const val PROGRESS_UPDATE_INTERVAL_MS = 200L
        const val MIN_FREE_SPACE_BYTES = 2L * 1024 * 1024
    }
}

private const val LEGACY_SINGLE_CHUNK_BYTES = 512L * 1024L
internal const val MAX_TRACK_DOWNLOAD_BYTES = 256L * 1024L * 1024L
internal const val CHUNK_MAX_ATTEMPTS = 4
internal const val CHUNK_RETRY_BASE_DELAY_MS = 500L
internal const val CHUNK_RETRY_MAX_DELAY_MS = 4000L

internal data class DownloadedChunk(
    val bytesWritten: Long,
    val contentRangeStart: Long?,
    val totalBytes: Long?,
    val mimeType: String,
    val complete: Boolean = true,
)

internal fun mergeDownloadedChunks(
    accumulated: DownloadedChunk?,
    next: DownloadedChunk,
): DownloadedChunk {
    if (accumulated == null) return next
    val knownTotal = accumulated.totalBytes
    if (knownTotal != null &&
        next.totalBytes != null &&
        knownTotal != next.totalBytes
    ) {
        throw DownloadSizeMismatchException()
    }
    return DownloadedChunk(
        bytesWritten = accumulated.bytesWritten + next.bytesWritten,
        contentRangeStart = accumulated.contentRangeStart ?: next.contentRangeStart,
        totalBytes = knownTotal ?: next.totalBytes,
        mimeType = next.mimeType,
        complete = next.complete,
    )
}

internal class DownloadSizeMismatchException : IOException()

internal fun isRetryableDownloadStatus(statusCode: Int): Boolean =
    statusCode == 401 ||
        statusCode == 408 ||
        statusCode == 429 ||
        statusCode in 500..599

internal fun chunkRetryDelayMs(
    failedAttempt: Int,
    jitterFraction: Double = Random.nextDouble(-0.2, 0.2),
): Long {
    val exponent = (failedAttempt - 1).coerceIn(0, 4)
    val base = (CHUNK_RETRY_BASE_DELAY_MS shl exponent)
        .coerceAtMost(CHUNK_RETRY_MAX_DELAY_MS)
    val jitter = jitterFraction.coerceIn(-0.2, 0.2)
    return (base * (1.0 + jitter))
        .toLong()
        .coerceAtLeast(0L)
}

internal fun isUsableDownloadedFileSize(sizeBytes: Long): Boolean =
    sizeBytes > 0L && sizeBytes != LEGACY_SINGLE_CHUNK_BYTES

internal fun isTrackSizeWithinLimit(sizeBytes: Long): Boolean =
    sizeBytes in 0L..MAX_TRACK_DOWNLOAD_BYTES

internal data class DownloadContentRange(
    val start: Long,
    val end: Long,
    val total: Long?,
)

internal fun parseDownloadContentRange(header: String?): DownloadContentRange? {
    val value = header?.trim().orEmpty()
    if (!value.startsWith("bytes ", ignoreCase = true)) return null
    val spec = value.substringAfter(' ').trim()
    val slash = spec.lastIndexOf('/')
    if (slash <= 0 || slash == spec.lastIndex) return null
    val rangePart = spec.substring(0, slash).trim()
    val totalPart = spec.substring(slash + 1).trim()
    val dash = rangePart.indexOf('-')
    if (dash <= 0 || dash == rangePart.lastIndex) return null
    val start = rangePart.substring(0, dash).trim().toLongOrNull() ?: return null
    val end = rangePart.substring(dash + 1).trim().toLongOrNull() ?: return null
    val total = totalPart.toLongOrNull()
    if (total != null && (start < 0 || end < start || total <= end)) return null
    return DownloadContentRange(start = start, end = end, total = total)
}
