package app.music.data.sync

import app.music.data.api.ListeningEventDto
import app.music.data.api.MusicApiClient
import app.music.data.local.EventQueue
import app.music.data.local.PendingEventRecord
import app.music.domain.ApiException
import app.music.domain.AuthenticationExpiredException
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlin.concurrent.Volatile

/**
 * Uploads locally persisted listening events in batches. Rows are removed only
 * after the backend accepted the batch, and a failed upload keeps them for the
 * next flush. All public flush operations are serialized so concurrent callers
 * never send the same rows twice.
 */
class EventSyncManager(
    private val api: MusicApiClient,
    private val eventQueue: EventQueue,
    private val scope: CoroutineScope = CoroutineScope(SupervisorJob() + Dispatchers.Default),
    private val batchSize: Int = DEFAULT_BATCH_SIZE,
    private val retryAttempts: Int = DEFAULT_MAX_ATTEMPTS,
    private val retryDelayMs: Long = DEFAULT_RETRY_DELAY_MS,
    private val periodicIntervalMs: Long = DEFAULT_PERIODIC_INTERVAL_MS,
    private val databaseDispatcher: CoroutineDispatcher = Dispatchers.Default,
    private val networkDispatcher: CoroutineDispatcher = databaseDispatcher,
) {
    init {
        require(batchSize > 0) { "batchSize must be positive" }
        require(retryAttempts >= 1) { "retryAttempts must be at least 1" }
        require(retryDelayMs >= 0) { "retryDelayMs must not be negative" }
        require(periodicIntervalMs > 0) { "periodicIntervalMs must be positive" }
    }

    private val flushMutex = Mutex()

    @Volatile
    private var periodicJob: Job? = null

    val isRunning: Boolean
        get() = periodicJob?.isActive == true

    /**
     * Starts the 30-second background synchronization loop. Calling it more
     * than once is safe and does not create duplicate jobs.
     */
    fun start() {
        if (periodicJob?.isActive == true) return
        periodicJob = scope.launch {
            while (isActive) {
                delay(periodicIntervalMs)
                flushWithRetry()
            }
        }
    }

    fun stop() {
        periodicJob?.cancel()
        periodicJob = null
    }

    /**
     * Sends all queued batches once. A failed batch stays in the queue.
     */
    suspend fun flushNow(): Int = flushInternal(maxAttempts = 1)

    /**
     * Sends queued batches, retrying a failed batch with exponential backoff.
     * Returns the total number of events removed from the queue.
     */
    suspend fun flushWithRetry(maxAttempts: Int = retryAttempts): Int =
        flushInternal(maxAttempts = maxAttempts.coerceAtLeast(1))

    private suspend fun flushInternal(maxAttempts: Int): Int = flushMutex.withLock {
        var totalSent = 0
        while (true) {
            val batch = withContext(databaseDispatcher) {
                eventQueue.selectBatch(batchSize)
            }
            if (batch.isEmpty()) break
            if (!sendBatchWithRetry(batch, maxAttempts)) break
            withContext(databaseDispatcher) {
                eventQueue.deleteByIds(batch.map { it.id })
            }
            totalSent += batch.size
        }
        totalSent
    }

    private suspend fun sendBatchWithRetry(
        batch: List<PendingEventRecord>,
        maxAttempts: Int,
    ): Boolean {
        val events = batch.map { record ->
            ListeningEventDto(
                trackId = record.trackId,
                eventType = record.eventType,
                listenPercent = record.listenPercent,
                occurredAt = record.occurredAt,
                recommendationId = record.recommendationId?.takeIf { it.isNotBlank() },
            )
        }
        for (attempt in 1..maxAttempts) {
            try {
                withContext(networkDispatcher) {
                    api.ingestEvents(events)
                }
                return true
            } catch (error: CancellationException) {
                throw error
            } catch (_: AuthenticationExpiredException) {
                return false
            } catch (error: ApiException) {
                if (error.statusCode == 401 || error.statusCode == 403) return false
                if (attempt == maxAttempts) return false
            } catch (_: Exception) {
                if (attempt == maxAttempts) return false
            }
            if (attempt < maxAttempts) {
                val factor = 1L shl (attempt - 1).coerceAtMost(20)
                delay(retryDelayMs * factor)
            }
        }
        return false
    }

    companion object {
        const val DEFAULT_BATCH_SIZE = 100
        const val DEFAULT_MAX_ATTEMPTS = 3
        const val DEFAULT_RETRY_DELAY_MS = 1_000L
        const val DEFAULT_PERIODIC_INTERVAL_MS = 30_000L
    }
}
