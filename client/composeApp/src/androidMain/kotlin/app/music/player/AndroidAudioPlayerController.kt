package app.music.player

import android.content.ComponentName
import android.content.Context
import android.net.Uri
import android.os.Handler
import android.os.Looper
import android.util.Log
import androidx.annotation.OptIn
import androidx.media3.common.MediaItem
import androidx.media3.common.MediaMetadata
import androidx.media3.common.PlaybackException
import androidx.media3.common.Player
import androidx.media3.common.util.UnstableApi
import androidx.media3.datasource.HttpDataSource
import androidx.media3.session.MediaController
import androidx.media3.session.SessionToken
import app.music.domain.AudioPlayerController
import app.music.domain.AppLanguage
import app.music.domain.AudioStreamOption
import app.music.domain.ListeningEvent
import app.music.domain.MusicRepository
import app.music.domain.PlaybackState
import app.music.domain.PlaybackStatus
import app.music.domain.QueueItem
import app.music.domain.ResolvedAudioStream
import app.music.domain.SettingsRepository
import app.music.domain.Track
import app.music.domain.TrackDownloadManager
import app.music.extractor.AudioSourceProvider
import app.music.ui.AppStrings
import app.music.ui.stringsFor
import com.google.common.util.concurrent.ListenableFuture
import com.google.common.util.concurrent.MoreExecutors
import kotlin.coroutines.cancellation.CancellationException
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

@OptIn(UnstableApi::class)
class AndroidAudioPlayerController(
    context: Context,
    private val audioSourceProvider: AudioSourceProvider,
    private val musicRepository: MusicRepository,
    private val trackDownloadManager: TrackDownloadManager,
    private val settingsRepository: SettingsRepository,
    private val ioDispatcher: CoroutineDispatcher = Dispatchers.IO,
) : AudioPlayerController {
    private val appContext = context.applicationContext
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
    private val progressPoller = UiProgressPoller(
        scope = scope,
        intervalMs = PROGRESS_POLL_INTERVAL_MS,
        onTick = ::refreshFromPlayer,
    )
    private val mainHandler = Handler(Looper.getMainLooper())
    private val controllerReady = CompletableDeferred<MediaController>()

    private val _state = MutableStateFlow(PlaybackState())
    override val state: StateFlow<PlaybackState> = _state.asStateFlow()

    private val tracker = TrackEventTracker(emit = ::persistEvent)

    private var controller: MediaController? = null
    private var controllerFuture: ListenableFuture<MediaController>? = null
    private var activeLaunchJob: Job? = null
    private var activeSyncJob: Job? = null
    private var activeMediaId: String? = null
    private var handledEndedMediaId: String? = null
    private var generation: Long = 0
    private var queueRevision: Long = 0
    private var released = false

    private var prefetched: PrefetchedStream? = null
    private var prefetchJob: Job? = null
    private var prefetchTimerJob: Job? = null
    private var prefetchAttemptedIndex: Int? = null

    private var activeStream: ResolvedAudioStream? = null
    private var activeCandidates: List<AudioStreamOption> = emptyList()
    private var activeCandidateIndex: Int = -1
    private var freshRecoveryAttempts: Int = 0
    private var recoveryJob: Job? = null

    private fun playerStrings(): AppStrings = stringsFor(
        runCatching { settingsRepository.language() }.getOrDefault(AppLanguage.RUSSIAN),
    )

    private val nextHandler: () -> Unit = {
        if (!released) scope.launch { next() }
    }
    private val previousHandler: () -> Unit = {
        if (!released) scope.launch { previous() }
    }

    private val playerListener = object : Player.Listener {
        override fun onIsPlayingChanged(isPlaying: Boolean) {
            if (isPlaying) {
                freshRecoveryAttempts = 0
            }
            refreshFromPlayer()
        }

        override fun onPlaybackStateChanged(playbackState: Int) {
            refreshFromPlayer()
        }

        override fun onMediaItemTransition(mediaItem: MediaItem?, reason: Int) {
            refreshFromPlayer()
        }

        override fun onPlayerError(error: PlaybackException) {
            val expectedId = activeMediaId ?: return
            val actualId = controller?.currentMediaItem?.mediaId
            if (actualId != null && actualId != expectedId) return
            handlePlaybackError(error)
        }
    }

    init {
        PlaybackNavigationDispatcher.register(nextHandler, previousHandler)
        if (Looper.myLooper() == Looper.getMainLooper()) {
            connectToService()
        } else {
            mainHandler.post { if (!released) connectToService() }
        }
    }

    private fun connectToService() {
        val token = SessionToken(
            appContext,
            ComponentName(appContext, PlaybackService::class.java),
        )
        val future = MediaController.Builder(appContext, token)
            .setApplicationLooper(Looper.getMainLooper())
            .buildAsync()
        controllerFuture = future
        future.addListener(
            {
                if (released) return@addListener
                val handleConnection = Runnable {
                    if (released) return@Runnable
                    try {
                        val connected = future.get()
                        if (released) return@Runnable
                        controller = connected
                        connected.addListener(playerListener)
                        controllerReady.complete(connected)
                    } catch (error: Throwable) {
                        if (released) return@Runnable
                        val cause =
                            (error as? java.util.concurrent.ExecutionException)?.cause ?: error
                        controllerReady.completeExceptionally(cause)
                        _state.update {
                            it.copy(
                                status = PlaybackStatus.ERROR,
                                errorMessage = playerStrings().messages
                                    .playbackServiceConnectFailed(
                                        cause.message ?: playerStrings().common.unknown,
                                    ),
                            )
                        }
                    }
                }
                if (Looper.myLooper() == Looper.getMainLooper()) {
                    handleConnection.run()
                } else {
                    mainHandler.post(handleConnection)
                }
            },
            MoreExecutors.directExecutor(),
        )
    }

    override fun setUiActive(active: Boolean) {
        if (released) return
        // Sync immediately on return to foreground, then poll at 500 ms only
        // while the screen is active. Background playback still receives
        // one-off events from the MediaController listener.
        progressPoller.setActive(active)
    }

    override suspend fun play(track: Track, queue: List<Track>) {
        withContext(Dispatchers.Main.immediate) {
            if (released) return@withContext
            val plan = PlaybackQueuePlanner.plan(track, queue)
            startPlanned(
                plan = plan,
                manualSwitch = true,
                prefetched = null,
                queueChanged = true,
            )
        }
    }

    override suspend fun playQueue(items: List<QueueItem>, startIndex: Int) {
        withContext(Dispatchers.Main.immediate) {
            if (released) return@withContext
            val plan = PlaybackQueuePlanner.planQueue(items, startIndex) ?: return@withContext
            startPlanned(
                plan = plan,
                manualSwitch = true,
                prefetched = null,
                queueChanged = true,
            )
        }
    }

    override suspend fun replaceQueue(items: List<QueueItem>, startIndex: Int) {
        withContext(Dispatchers.Main.immediate) {
            if (released) return@withContext
            val plan = PlaybackQueuePlanner.planQueue(items, startIndex) ?: return@withContext
            val snapshot = _state.value
            val currentItem = snapshot.queueItems.getOrNull(snapshot.currentIndex)
            val keepsCurrentPlayback = snapshot.currentTrack != null &&
                currentItem != null &&
                currentItem.recommendationId == plan.currentItem.recommendationId &&
                PlaybackQueuePlanner.sameTrack(currentItem.track, plan.currentItem.track)
            if (!keepsCurrentPlayback) {
                startPlanned(
                    plan = plan,
                    manualSwitch = true,
                    prefetched = null,
                    queueChanged = true,
                )
                return@withContext
            }

            queueRevision++
            resetPrefetchState()
            _state.update { latest ->
                if (latest.currentTrack == null) {
                    latest
                } else {
                    latest.copy(
                        queue = plan.queue,
                        queueItems = plan.queueItems,
                        currentIndex = plan.currentIndex,
                        currentTrack = plan.currentTrack,
                        currentRecommendationId = plan.currentItem.recommendationId
                            ?.takeIf { it.isNotBlank() },
                    )
                }
            }
            maybeStartPrefetch(_state.value)
            schedulePrefetchTimer(_state.value)
        }
    }

    override suspend fun appendQueue(items: List<QueueItem>) {
        withContext(Dispatchers.Main.immediate) {
            if (released || items.isEmpty()) return@withContext
            queueRevision++
            resetPrefetchState()
            _state.update { latest ->
                val combined = PlaybackQueuePlanner.append(latest.queueItems, items)
                latest.copy(
                    queueItems = combined,
                    queue = combined.map { it.track },
                )
            }
            maybeStartPrefetch(_state.value)
            schedulePrefetchTimer(_state.value)
        }
    }

    override fun togglePlayPause() {
        scope.launch {
            if (released) return@launch
            val snapshot = _state.value
            when (snapshot.status) {
                PlaybackStatus.PLAYING -> {
                    captureProgressFromPlayer()
                    val connected = controller ?: return@launch
                    connected.pause()
                    cancelPrefetchTimer()
                    val duration = effectiveDuration(connected, snapshot)
                    val position = livePosition(connected, duration)
                    _state.update { latest ->
                        if (latest.status == PlaybackStatus.PLAYING) {
                            latest.copy(
                                status = PlaybackStatus.PAUSED,
                                positionMs = position,
                                durationMs = if (duration > 0) duration else latest.durationMs,
                            )
                        } else {
                            latest
                        }
                    }
                }

                PlaybackStatus.PAUSED -> {
                    val connected = controller ?: return@launch
                    connected.play()
                    _state.update { latest ->
                        if (latest.status == PlaybackStatus.PAUSED) {
                            latest.copy(status = PlaybackStatus.PLAYING, errorMessage = null)
                        } else {
                            latest
                        }
                    }
                    schedulePrefetchTimer(_state.value)
                }

                PlaybackStatus.ENDED,
                PlaybackStatus.ERROR,
                PlaybackStatus.IDLE,
                -> {
                    val items = snapshot.queueItems
                    if (items.isEmpty() || snapshot.currentTrack == null) return@launch
                    val index = snapshot.currentIndex.coerceIn(0, items.lastIndex)
                    startPlanned(
                        plan = PlaybackPlan(items, index),
                        manualSwitch = true,
                        prefetched = null,
                        queueChanged = false,
                    )
                }

                PlaybackStatus.LOADING -> Unit
            }
        }
    }

    override suspend fun next() {
        withContext(Dispatchers.Main.immediate) {
            if (released) return@withContext
            val snapshot = _state.value
            if (snapshot.queueItems.isEmpty()) return@withContext
            val targetIndex = PlaybackQueuePlanner.nextIndex(
                snapshot.currentIndex,
                snapshot.queueItems.size,
            )
            if (targetIndex == null) {
                finishQueueAtEnd()
            } else {
                startPlanned(
                    plan = PlaybackPlan(snapshot.queueItems, targetIndex),
                    manualSwitch = true,
                    prefetched = null,
                    queueChanged = false,
                )
            }
        }
    }

    override suspend fun previous() {
        withContext(Dispatchers.Main.immediate) {
            if (released) return@withContext
            val snapshot = _state.value
            if (snapshot.queueItems.isEmpty()) return@withContext
            val targetIndex = PlaybackQueuePlanner.previousIndex(snapshot.currentIndex)
                ?: return@withContext
            if (targetIndex in snapshot.queueItems.indices) {
                startPlanned(
                    plan = PlaybackPlan(snapshot.queueItems, targetIndex),
                    manualSwitch = true,
                    prefetched = null,
                    queueChanged = false,
                )
            }
        }
    }

    override fun seekTo(positionMs: Long) {
        scope.launch {
            if (released) return@launch
            val connected = controller ?: return@launch
            if (activeMediaId == null) return@launch
            val snapshot = _state.value
            val duration = effectiveDuration(connected, snapshot)
            val target = if (duration > 0) {
                positionMs.coerceIn(0, duration)
            } else {
                positionMs.coerceAtLeast(0)
            }
            connected.seekTo(target)
            tracker.onProgress(target, duration.takeIf { it > 0 })
            _state.update { latest ->
                if (latest.currentTrack == null) {
                    latest
                } else {
                    latest.copy(positionMs = target)
                }
            }
            maybeStartPrefetch(_state.value)
            schedulePrefetchTimer(_state.value)
        }
    }

    override suspend fun stop() {
        withContext(Dispatchers.Main.immediate) {
            if (released) return@withContext
            activeLaunchJob?.cancel()
            activeSyncJob?.cancel()
            activeLaunchJob = null
            activeSyncJob = null
            generation++
            queueRevision++

            captureProgressFromPlayer()
            tracker.onManualStop()
            tracker.reset()
            activeMediaId = null
            handledEndedMediaId = null
            resetPrefetchState()
            resetPlaybackRecovery()

            controller?.let { connected ->
                connected.pause()
                connected.stop()
            }
            _state.value = PlaybackState()
        }
    }

    override fun release() {
        if (released) return
        released = true
        generation++
        queueRevision++
        activeLaunchJob?.cancel()
        activeSyncJob?.cancel()
        resetPrefetchState()
        resetPlaybackRecovery()
        progressPoller.stop()
        activeLaunchJob = null
        activeSyncJob = null
        scope.cancel()
        controllerReady.cancel()
        PlaybackNavigationDispatcher.unregister(nextHandler, previousHandler)

        val connected = controller
        controller = null
        val future = controllerFuture
        controllerFuture = null
        val releaseAction = Runnable {
            if (connected != null) {
                connected.removeListener(playerListener)
                connected.release()
            } else if (future != null) {
                MediaController.releaseFuture(future)
            }
        }
        if (Looper.myLooper() == Looper.getMainLooper()) {
            releaseAction.run()
        } else {
            mainHandler.post(releaseAction)
        }
    }

    private suspend fun startPlanned(
        plan: PlaybackPlan,
        manualSwitch: Boolean,
        prefetched: PrefetchedStream?,
        queueChanged: Boolean,
    ) {
        if (released) return
        activeLaunchJob?.cancel()
        activeSyncJob?.cancel()
        activeLaunchJob = null
        activeSyncJob = null
        val launchGeneration = ++generation

        captureProgressFromPlayer()
        if (manualSwitch) {
            tracker.onManualSwitch()
        }
        if (queueChanged) {
            queueRevision++
        }
        resetPrefetchState()
        resetPlaybackRecovery()
        activeMediaId = null
        handledEndedMediaId = null
        controller?.pause()

        val currentItem = plan.currentItem
        val durationMs = currentItem.track.durationSec.toLong()
            .coerceAtLeast(0) * MILLIS_PER_SECOND
        _state.value = PlaybackState(
            currentTrack = currentItem.track,
            queue = plan.queue,
            queueItems = plan.queueItems,
            currentIndex = plan.currentIndex,
            currentRecommendationId = currentItem.recommendationId
                ?.takeIf { it.isNotBlank() },
            status = PlaybackStatus.LOADING,
            positionMs = 0,
            durationMs = durationMs,
            bufferedPositionMs = 0,
            errorMessage = null,
        )

        val gate = RelatedTracksSubmitGate()
        val launchJob = scope.launch {
            launchPlan(
                launchGeneration = launchGeneration,
                plan = plan,
                prefetched = prefetched,
                gate = gate,
            )
        }
        activeLaunchJob = launchJob
        try {
            launchJob.join()
        } catch (cancelled: CancellationException) {
            launchJob.cancel()
            throw cancelled
        }
    }

    private suspend fun launchPlan(
        launchGeneration: Long,
        plan: PlaybackPlan,
        prefetched: PrefetchedStream?,
        gate: RelatedTracksSubmitGate,
    ) {
        val requestedItem = plan.currentItem
        val requestedTrack = requestedItem.track
        try {
            if (prefetched != null) {
                val preparedTrack = prefetched.preparedItem.track
                applyResolvedTrack(plan.currentIndex, preparedTrack)
                val latestTrack = _state.value.currentTrack ?: preparedTrack
                startResolvedSync(launchGeneration, plan.currentIndex, latestTrack, gate)
                gate.onCanonicalTrackResolved(latestTrack.id)
                gate.onStreamResolved(prefetched.stream.relatedTracks)
                submitRelatedIfReady(launchGeneration, gate)
                playPrepared(
                    launchGeneration = launchGeneration,
                    plan = plan,
                    track = latestTrack,
                    stream = prefetched.stream,
                )
                return
            }

            val stream = resolvePlaybackStream(requestedTrack)
            if (launchGeneration != generation || released) return
            if (stream.url.isBlank() || stream.playableCandidates.isEmpty()) {
                throw IllegalStateException(playerStrings().messages.playbackStreamLinkFailed)
            }

            val resolvedTrack = stream.resolvedTrack ?: requestedTrack
            applyResolvedTrack(plan.currentIndex, resolvedTrack)
            val latestTrack = _state.value.currentTrack ?: resolvedTrack
            startResolvedSync(launchGeneration, plan.currentIndex, latestTrack, gate)

            gate.onStreamResolved(stream.relatedTracks)
            submitRelatedIfReady(launchGeneration, gate)

            playPrepared(
                launchGeneration = launchGeneration,
                plan = plan,
                track = latestTrack,
                stream = stream,
            )
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (error: Throwable) {
            if (launchGeneration == generation && !released) {
                failPlayback(
                    error.message?.takeIf { it.isNotBlank() }
                        ?: playerStrings().messages.playbackPrepareFailed,
                )
            }
        }
    }

    private fun startResolvedSync(
        launchGeneration: Long,
        queueIndex: Int,
        resolvedTrack: Track,
        gate: RelatedTracksSubmitGate,
    ) {
        // Tracks without a yt_music source (for example Deezer wave tracks)
        // are resolved on the backend by /tracks/{id}/stream, which also
        // persists the discovered source. There is nothing to send to
        // /tracks/resolve-sync in that case.
        if (!resolvedTrack.hasUsableYouTubeSource) return
        activeSyncJob?.cancel()
        activeSyncJob = scope.launch {
            syncResolvedTrack(
                launchGeneration = launchGeneration,
                queueIndex = queueIndex,
                original = resolvedTrack,
                gate = gate,
            )
        }
    }

    private suspend fun playPrepared(
        launchGeneration: Long,
        plan: PlaybackPlan,
        track: Track,
        stream: ResolvedAudioStream,
    ) {
        val connected = controllerReady.await()
        if (launchGeneration != generation || released) return
        val playable = stream.playableCandidates
        if (stream.url.isBlank() || playable.isEmpty()) {
            throw IllegalStateException(playerStrings().messages.playbackStreamLinkFailed)
        }
        recoveryJob?.cancel()
        recoveryJob = null
        activeStream = stream
        activeCandidates = playable
        activeCandidateIndex = 0
        freshRecoveryAttempts = 0

        // resolve-sync may have completed while we were waiting for the media
        // controller connection; prefer the canonical state over the local copy.
        val latestTrack = _state.value.queueItems
            .getOrNull(plan.currentIndex)
            ?.track
            ?: _state.value.currentTrack
            ?: track
        val durationHintMs = stream.durationSec
            .takeIf { it > 0 }
            ?.times(MILLIS_PER_SECOND)
            ?: latestTrack.durationSec.toLong()
                .takeIf { it > 0 }
                ?.times(MILLIS_PER_SECOND)
            ?: 0L
        val currentItem = _state.value.queueItems.getOrNull(plan.currentIndex)
        val recommendationId = currentItem?.recommendationId
            ?.takeIf { it.isNotBlank() }
        val mediaId = "music:$launchGeneration:${plan.currentIndex}"
        val mediaItem = buildMediaItem(latestTrack, stream, mediaId)

        tracker.onPlaybackStarted(latestTrack, durationHintMs, recommendationId)
        activeMediaId = mediaId
        handledEndedMediaId = null
        _state.update { latest ->
            latest.copy(
                currentTrack = latestTrack,
                queueItems = latest.queueItems,
                queue = latest.queueItems.map { it.track },
                currentRecommendationId = recommendationId,
                durationMs = if (durationHintMs > 0) durationHintMs else latest.durationMs,
                status = PlaybackStatus.LOADING,
                positionMs = 0,
                bufferedPositionMs = 0,
                errorMessage = null,
            )
        }

        connected.setMediaItem(mediaItem)
        connected.prepare()
        connected.play()
        schedulePrefetchTimer(_state.value)
    }

    private suspend fun syncResolvedTrack(
        launchGeneration: Long,
        queueIndex: Int,
        original: Track,
        gate: RelatedTracksSubmitGate,
    ) {
        try {
            val synced = withContext(ioDispatcher) {
                musicRepository.resolveAndSync(original)
            }
            if (launchGeneration != generation || released) return

            val merged = mergeSyncedTrack(original, synced)
            applyResolvedTrack(queueIndex, merged)
            if (_state.value.currentIndex == queueIndex) {
                tracker.onCanonicalTrackResolved(merged)
                gate.onCanonicalTrackResolved(merged.id)
                submitRelatedIfReady(launchGeneration, gate)
            }
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (_: Throwable) {
            // Sync is best-effort and must never block or abort playback.
        }
    }

    private fun applyResolvedTrack(queueIndex: Int, resolvedTrack: Track) {
        _state.update { latest ->
            if (queueIndex !in latest.queueItems.indices) return@update latest
            val updatedItems = latest.queueItems.toMutableList()
            val existing = updatedItems[queueIndex]
            val merged = mergeSyncedTrack(existing.track, resolvedTrack)
            updatedItems[queueIndex] = existing.copy(track = merged)
            val currentIndex = latest.currentIndex
            val currentItem = updatedItems.getOrNull(currentIndex)
            latest.copy(
                currentTrack = if (currentIndex == queueIndex) merged else latest.currentTrack,
                queue = updatedItems.map { it.track },
                queueItems = updatedItems,
                currentRecommendationId = currentItem?.recommendationId
                    ?.takeIf { it.isNotBlank() },
            )
        }
    }

    private suspend fun finishQueueAtEnd() {
        activeLaunchJob?.cancel()
        activeSyncJob?.cancel()
        activeLaunchJob = null
        activeSyncJob = null
        generation++

        captureProgressFromPlayer()
        tracker.onManualSwitch()
        activeMediaId = null
        handledEndedMediaId = null
        resetPrefetchState()
        resetPlaybackRecovery()

        val snapshot = _state.value
        val connected = controller
        val duration = connected?.let { effectiveDuration(it, snapshot) } ?: snapshot.durationMs
        if (connected != null) {
            connected.pause()
            if (duration > 0) connected.seekTo(duration)
        }
        _state.value = snapshot.copy(
            status = PlaybackStatus.ENDED,
            positionMs = if (duration > 0) duration else snapshot.positionMs,
            durationMs = if (duration > 0) duration else snapshot.durationMs,
            bufferedPositionMs = if (duration > 0) duration else snapshot.bufferedPositionMs,
            errorMessage = null,
        )
    }

    private fun refreshFromPlayer() {
        val connected = controller ?: return
        val expectedMediaId = activeMediaId ?: return
        if (connected.currentMediaItem?.mediaId != expectedMediaId) return
        if (released) return

        val snapshot = _state.value
        if (snapshot.status == PlaybackStatus.ERROR) return

        val duration = effectiveDuration(connected, snapshot)
        val playbackState = connected.playbackState
        if (playbackState == Player.STATE_ENDED) {
            if (handledEndedMediaId == expectedMediaId) return
            handledEndedMediaId = expectedMediaId
            cancelPrefetchTimer()

            tracker.onEnded(duration.takeIf { it > 0 })
            _state.update { latest ->
                if (activeMediaId != expectedMediaId) return@update latest
                latest.copy(
                    status = PlaybackStatus.ENDED,
                    positionMs = duration,
                    durationMs = if (duration > 0) duration else latest.durationMs,
                    bufferedPositionMs = duration,
                    errorMessage = null,
                )
            }

            val latest = _state.value
            val nextIndex = PlaybackQueuePlanner.nextIndex(
                latest.currentIndex,
                latest.queueItems.size,
            )
            if (nextIndex != null && !released) {
                val prefetchedForNext = takePrefetchedFor(nextIndex)
                prefetchJob?.cancel()
                prefetchJob = null
                scope.launch {
                    startPlanned(
                        plan = PlaybackPlan(latest.queueItems, nextIndex),
                        manualSwitch = false,
                        prefetched = prefetchedForNext,
                        queueChanged = false,
                    )
                }
            } else {
                activeMediaId = null
                handledEndedMediaId = null
                resetPrefetchState()
            }
            return
        }

        val position = livePosition(connected, duration)
        val rawBuffered = connected.bufferedPosition.coerceAtLeast(position)
        val buffered = if (duration > 0) rawBuffered.coerceAtMost(duration) else rawBuffered

        val status = when {
            connected.isPlaying -> PlaybackStatus.PLAYING
            playbackState == Player.STATE_BUFFERING -> PlaybackStatus.LOADING
            snapshot.status == PlaybackStatus.ENDED -> PlaybackStatus.ENDED
            snapshot.status == PlaybackStatus.LOADING && connected.playWhenReady ->
                PlaybackStatus.LOADING
            else -> PlaybackStatus.PAUSED
        }

        tracker.onProgress(position, duration.takeIf { it > 0 })
        _state.update { latest ->
            if (activeMediaId != expectedMediaId) return@update latest
            latest.copy(
                status = status,
                positionMs = position,
                durationMs = if (duration > 0) duration else latest.durationMs,
                bufferedPositionMs = buffered,
                errorMessage = null,
            )
        }
        maybeStartPrefetch(_state.value)
        schedulePrefetchTimer(_state.value)
    }

    private fun captureProgressFromPlayer() {
        val connected = controller ?: return
        val expectedMediaId = activeMediaId ?: return
        if (connected.currentMediaItem?.mediaId != expectedMediaId) return
        val snapshot = _state.value
        val duration = effectiveDuration(connected, snapshot)
        val position = livePosition(connected, duration)
        tracker.onProgress(position, duration.takeIf { it > 0 })
    }

    private fun handlePlaybackError(error: PlaybackException) {
        val httpStatus = extractPlaybackHttpStatus(error)
        val errorCodeName = error.errorCodeName
        if (isLocalStream(activeStream)) {
            // A damaged or legacy truncated local file must never block
            // playback: drop the local copy and continue from the network.
            _state.value.currentTrack?.let(trackDownloadManager::removeTrackDownload)
            freshRecoveryAttempts = 1
            startFreshResolveRecovery(error, httpStatus = null, attempt = 1)
            return
        }
        if (shouldRecoverPlaybackError(httpStatus, errorCodeName)) {
            if (shouldTryAnotherAudioStream(httpStatus)) {
                val nextIndex = nextAudioCandidateIndex(
                    candidateCount = activeCandidates.size,
                    currentIndex = activeCandidateIndex,
                )
                if (nextIndex != null) {
                    val startPositionMs = currentRecoveryPositionMs()
                    recoveryJob?.cancel()
                    recoveryJob = scope.launch {
                        try {
                            playStreamCandidate(
                                stream = activeStream,
                                candidateIndex = nextIndex,
                                startPositionMs = startPositionMs,
                                mediaIdSuffix = "fallback",
                            )
                        } catch (cancelled: CancellationException) {
                            throw cancelled
                        } catch (_: Throwable) {
                            failPlayback(formatPlaybackErrorMessage(errorCodeName, httpStatus))
                        }
                    }
                    return
                }
            }
            val maxAttempts = maxFreshRecoveryAttempts(httpStatus, errorCodeName)
            if (freshRecoveryAttempts < maxAttempts) {
                freshRecoveryAttempts++
                startFreshResolveRecovery(error, httpStatus, freshRecoveryAttempts)
                return
            }
        }
        failPlayback(formatPlaybackErrorMessage(errorCodeName, httpStatus))
    }

    private fun isLocalStream(stream: ResolvedAudioStream?): Boolean =
        stream?.url?.startsWith("file:", ignoreCase = true) == true

    private fun startFreshResolveRecovery(
        error: PlaybackException,
        httpStatus: Int?,
        attempt: Int,
    ) {
        val snapshot = _state.value
        val track = snapshot.currentTrack ?: run {
            failPlayback(formatPlaybackErrorMessage(error.errorCodeName, httpStatus))
            return
        }
        val startPositionMs = currentRecoveryPositionMs(snapshot)
        val expectedGeneration = generation
        val delayMs = playbackRecoveryDelayMs(httpStatus, error.errorCodeName, attempt)
        recoveryJob?.cancel()
        // Never reuse a prefetched URL for a recovery attempt.
        resetPrefetchState()
        recoveryJob = scope.launch {
            try {
                if (delayMs > 0L) {
                    _state.update { latest ->
                        if (latest.currentTrack == track) {
                            latest.copy(
                                status = PlaybackStatus.LOADING,
                                errorMessage = null,
                            )
                        } else {
                            latest
                        }
                    }
                    delay(delayMs)
                }
                if (released || expectedGeneration != generation) return@launch
                val fresh = withContext(ioDispatcher) {
                    audioSourceProvider.resolveAudioSource(track)
                }
                if (released || expectedGeneration != generation) return@launch
                val candidates = fresh.playableCandidates
                if (fresh.url.isBlank() || candidates.isEmpty()) {
                    error(playerStrings().messages.freshStreamFailed)
                }
                val resolvedTrack = fresh.resolvedTrack ?: track
                applyResolvedTrack(snapshot.currentIndex, resolvedTrack)
                activeStream = fresh
                activeCandidates = candidates
                activeCandidateIndex = 0
                playStreamCandidate(
                    stream = fresh,
                    candidateIndex = 0,
                    startPositionMs = startPositionMs,
                    mediaIdSuffix = "fresh-$attempt",
                )
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (_: Throwable) {
                if (expectedGeneration == generation && !released) {
                    val maxAttempts = maxFreshRecoveryAttempts(httpStatus, error.errorCodeName)
                    if (freshRecoveryAttempts < maxAttempts) {
                        freshRecoveryAttempts++
                        startFreshResolveRecovery(error, httpStatus, freshRecoveryAttempts)
                    } else {
                        failPlayback(
                            formatPlaybackErrorMessage(error.errorCodeName, httpStatus) +
                                playerStrings().messages.reResolveFailedSuffix,
                        )
                    }
                }
            }
        }
    }

    private suspend fun playStreamCandidate(
        stream: ResolvedAudioStream?,
        candidateIndex: Int,
        startPositionMs: Long,
        mediaIdSuffix: String,
    ) {
        val currentStream = stream ?: return
        val candidate = currentStream.playableCandidates.getOrNull(candidateIndex) ?: return
        val connected = controllerReady.await()
        if (released) return
        val snapshot = _state.value
        val track = snapshot.currentTrack ?: return
        val candidateStream = currentStream.copy(
            url = candidate.url,
            mimeType = candidate.mimeType,
            bitrate = candidate.bitrate,
            candidates = currentStream.playableCandidates,
        )
        val mediaId = "music:$generation:${snapshot.currentIndex}:$mediaIdSuffix:$candidateIndex"
        activeMediaId = mediaId
        activeCandidateIndex = candidateIndex
        handledEndedMediaId = null

        val safeStart = startPositionMs.coerceAtLeast(0L)
        Log.i(
            TAG,
            "retrying playback with audio candidate ${candidateIndex + 1}/${currentStream.playableCandidates.size}",
        )
        _state.update { latest ->
            latest.copy(
                status = PlaybackStatus.LOADING,
                positionMs = safeStart,
                bufferedPositionMs = safeStart,
                errorMessage = null,
            )
        }
        val mediaItem = buildMediaItem(track, candidateStream, mediaId)
        connected.setMediaItem(mediaItem, safeStart)
        connected.prepare()
        connected.play()
        schedulePrefetchTimer(_state.value)
    }

    private fun currentRecoveryPositionMs(snapshot: PlaybackState = _state.value): Long {
        val connected = controller
        val duration = connected?.let { effectiveDuration(it, snapshot) } ?: snapshot.durationMs
        val position = connected?.let { livePosition(it, duration) } ?: snapshot.positionMs
        return if (duration > 0L) position.coerceIn(0L, duration) else position.coerceAtLeast(0L)
    }

    private fun extractPlaybackHttpStatus(error: PlaybackException): Int? {
        val visited = HashSet<Throwable>()
        var cause: Throwable? = error
        while (cause != null && visited.add(cause)) {
            if (cause is HttpDataSource.InvalidResponseCodeException) {
                return cause.responseCode
            }
            cause = cause.cause
        }
        return null
    }

    private fun failPlayback(message: String) {
        resetPlaybackRecovery()
        activeSyncJob?.cancel()
        activeSyncJob = null
        resetPrefetchState()
        activeMediaId = null
        handledEndedMediaId = null
        tracker.reset()
        generation++
        _state.update { latest ->
            latest.copy(
                status = PlaybackStatus.ERROR,
                errorMessage = message,
            )
        }
    }

    private fun resetPlaybackRecovery() {
        recoveryJob?.cancel()
        recoveryJob = null
        activeStream = null
        activeCandidates = emptyList()
        activeCandidateIndex = -1
        freshRecoveryAttempts = 0
    }

    private fun maybeStartPrefetch(snapshot: PlaybackState) {
        if (released || activeMediaId == null) return
        if (snapshot.status != PlaybackStatus.PLAYING &&
            snapshot.status != PlaybackStatus.PAUSED
        ) {
            return
        }
        if (snapshot.queueItems.isEmpty()) return
        val currentIndex = snapshot.currentIndex
        val nextIndex = PlaybackQueuePlanner.nextIndex(
            currentIndex,
            snapshot.queueItems.size,
        ) ?: return
        if (!PrefetchPlanner.shouldRequest(
                positionMs = snapshot.positionMs,
                durationMs = snapshot.durationMs,
                currentIndex = currentIndex,
                queueSize = snapshot.queueItems.size,
                alreadyRequestedOrReady = prefetchAttemptedIndex == nextIndex ||
                    prefetched?.queueIndex == nextIndex,
            )
        ) {
            return
        }

        val nextItem = snapshot.queueItems[nextIndex]
        val expectedGeneration = generation
        val expectedRevision = queueRevision
        prefetchAttemptedIndex = nextIndex
        prefetchJob?.cancel()
        prefetchJob = scope.launch {
            val prepared = try {
                preparePrefetchedItem(
                    item = nextItem,
                    queueIndex = nextIndex,
                    expectedGeneration = expectedGeneration,
                    expectedRevision = expectedRevision,
                )
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (_: Throwable) {
                null
            }
            if (prepared == null) return@launch
            if (released) return@launch
            if (expectedGeneration != generation || expectedRevision != queueRevision) {
                return@launch
            }
            val currentItem = _state.value.queueItems.getOrNull(nextIndex) ?: return@launch
            if (currentItem != prepared.originalItem) return@launch
            prefetched = prepared
        }
    }

    private suspend fun preparePrefetchedItem(
        item: QueueItem,
        queueIndex: Int,
        expectedGeneration: Long,
        expectedRevision: Long,
    ): PrefetchedStream? {
        if (!isPrefetchContextValid(expectedGeneration, expectedRevision)) return null
        val originalTrack = item.track
        val stream = resolvePlaybackStream(originalTrack)
        if (!isPrefetchContextValid(expectedGeneration, expectedRevision)) return null
        if (stream.url.isBlank() || stream.playableCandidates.isEmpty()) return null

        val resolvedTrack = mergeSyncedTrack(
            originalTrack,
            stream.resolvedTrack ?: originalTrack,
        )
        // A fresh search result has a yt_music source but no canonical id yet:
        // bind it asynchronously during prefetch so the like button is enabled
        // by the time playback starts. Tracks without a yt_music source are
        // handled by the backend stream endpoint. Best-effort: a failed sync
        // must not discard the prefetched stream.
        val needsPrefetchSync = resolvedTrack.hasUsableYouTubeSource &&
            (originalTrack.id.isNullOrBlank() || !originalTrack.hasUsableYouTubeSource)
        val preparedTrack = if (!needsPrefetchSync) {
            resolvedTrack
        } else {
            try {
                withContext(ioDispatcher) {
                    musicRepository.resolveAndSync(resolvedTrack)
                }
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (_: Throwable) {
                resolvedTrack
            }
        }
        if (!isPrefetchContextValid(expectedGeneration, expectedRevision)) return null

        val preparedItem = item.copy(
            track = mergeSyncedTrack(resolvedTrack, preparedTrack),
        )
        return PrefetchedStream(
            queueRevision = expectedRevision,
            queueIndex = queueIndex,
            originalItem = item,
            preparedItem = preparedItem,
            stream = stream,
        )
    }

    private suspend fun resolvePlaybackStream(track: Track): ResolvedAudioStream {
        val local = withContext(ioDispatcher) {
            trackDownloadManager.localAudioFor(track)
        }
        if (local != null) {
            return ResolvedAudioStream(
                url = local.uri,
                mimeType = local.mimeType,
                bitrate = null,
                durationSec = local.track.durationSec.coerceAtLeast(0).toLong(),
                relatedTracks = emptyList(),
                resolvedTrack = local.track,
                candidates = listOf(
                    AudioStreamOption(
                        url = local.uri,
                        mimeType = local.mimeType,
                    ),
                ),
            )
        }
        // External/Deezer tracks may have no yt_music source yet; the
        // provider searches YouTube Music Songs before resolving streams.
        return withContext(ioDispatcher) {
            audioSourceProvider.resolveAudioSource(track)
        }
    }

    private fun isPrefetchContextValid(
        expectedGeneration: Long,
        expectedRevision: Long,
    ): Boolean = !released &&
        expectedGeneration == generation &&
        expectedRevision == queueRevision

    private fun takePrefetchedFor(index: Int): PrefetchedStream? {
        val candidate = prefetched
        prefetched = null
        if (candidate == null) return null
        if (candidate.queueRevision != queueRevision || candidate.queueIndex != index) return null
        val currentItem = _state.value.queueItems.getOrNull(index) ?: return null
        return if (currentItem == candidate.originalItem) candidate else null
    }

    private fun schedulePrefetchTimer(snapshot: PlaybackState) {
        cancelPrefetchTimer()
        if (released) return
        if (snapshot.status != PlaybackStatus.PLAYING) return
        val mediaId = activeMediaId ?: return
        val currentIndex = snapshot.currentIndex
        val nextIndex = PlaybackQueuePlanner.nextIndex(
            currentIndex,
            snapshot.queueItems.size,
        ) ?: return
        if (prefetchAttemptedIndex == nextIndex ||
            prefetched?.queueIndex == nextIndex ||
            prefetchJob?.isActive == true
        ) {
            return
        }

        val connected = controller ?: return
        val duration = effectiveDuration(connected, snapshot)
        if (duration <= 0L) return
        val position = livePosition(connected, duration)
        if (position >= PrefetchPlanner.thresholdMs(duration)) {
            maybeStartPrefetch(snapshot.copy(positionMs = position, durationMs = duration))
            return
        }
        val remaining = PrefetchPlanner.remainingUntilThresholdMs(position, duration)
        val expectedGeneration = generation
        prefetchTimerJob = scope.launch {
            if (remaining > 0L) delay(remaining)
            if (released ||
                expectedGeneration != generation ||
                activeMediaId != mediaId
            ) {
                return@launch
            }
            refreshFromPlayer()
            maybeStartPrefetch(_state.value)
        }
    }

    private fun cancelPrefetchTimer() {
        prefetchTimerJob?.cancel()
        prefetchTimerJob = null
    }

    private fun resetPrefetchState() {
        cancelPrefetchTimer()
        prefetchJob?.cancel()
        prefetchJob = null
        prefetched = null
        prefetchAttemptedIndex = null
    }

    private fun submitRelatedIfReady(
        launchGeneration: Long,
        gate: RelatedTracksSubmitGate,
    ) {
        if (launchGeneration != generation || released) return
        val submission = gate.takeReadySubmission() ?: return
        scope.launch {
            try {
                withContext(ioDispatcher) {
                    musicRepository.submitRelatedTracks(
                        trackId = submission.trackId,
                        items = submission.items,
                    )
                }
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (_: Throwable) {
                // Related-track crowd-sourcing is best-effort and never
                // affects playback.
            }
        }
    }

    private fun effectiveDuration(
        connected: MediaController,
        snapshot: PlaybackState,
    ): Long {
        if (connected.duration > 0) return connected.duration
        if (snapshot.durationMs > 0) return snapshot.durationMs
        return snapshot.currentTrack?.durationSec?.toLong()
            ?.coerceAtLeast(0)
            ?.times(MILLIS_PER_SECOND)
            ?: 0L
    }

    private fun livePosition(connected: MediaController, duration: Long): Long {
        val raw = connected.currentPosition.coerceAtLeast(0)
        return if (duration > 0) raw.coerceAtMost(duration) else raw
    }

    private fun buildMediaItem(
        track: Track,
        stream: ResolvedAudioStream,
        mediaId: String,
    ): MediaItem {
        val metadata = MediaMetadata.Builder()
            .setTitle(track.title)
            .setArtist(track.artist)
            .setIsPlayable(true)
            .apply {
                if (track.album.isNotBlank()) setAlbumTitle(track.album)
                if (track.coverUrl.isNotBlank()) setArtworkUri(Uri.parse(track.coverUrl))
            }
            .build()

        return MediaItem.Builder()
            .setMediaId(mediaId)
            .setUri(stream.url)
            .setMediaMetadata(metadata)
            .apply {
                stream.mimeType
                    ?.takeIf { it.isNotBlank() }
                    ?.let(::setMimeType)
            }
            .build()
    }

    private fun mergeSyncedTrack(original: Track, synced: Track): Track =
        synced.copy(
            id = synced.id?.takeIf { it.isNotBlank() } ?: original.id,
            artist = synced.artist.ifBlank { original.artist },
            title = synced.title.ifBlank { original.title },
            album = synced.album.ifBlank { original.album },
            durationSec = if (synced.durationSec > 0) synced.durationSec else original.durationSec,
            coverUrl = synced.coverUrl.ifBlank { original.coverUrl },
            sources = synced.sources.ifEmpty { original.sources },
            likedAt = synced.likedAt ?: original.likedAt,
        )

    private fun persistEvent(event: ListeningEvent) {
        scope.launch {
            try {
                withContext(ioDispatcher) {
                    musicRepository.enqueueEvent(event)
                }
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (_: Throwable) {
                return@launch
            }
            try {
                withContext(ioDispatcher) {
                    musicRepository.flushPendingEvents()
                }
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (_: Throwable) {
                // The event is already in the local pending queue.
            }
        }
    }

    private data class PrefetchedStream(
        val queueRevision: Long,
        val queueIndex: Int,
        val originalItem: QueueItem,
        val preparedItem: QueueItem,
        val stream: ResolvedAudioStream,
    )

    private companion object {
        const val TAG = "AudioPlayerController"
        const val PROGRESS_POLL_INTERVAL_MS = 500L
        const val MILLIS_PER_SECOND = 1_000L
    }
}
