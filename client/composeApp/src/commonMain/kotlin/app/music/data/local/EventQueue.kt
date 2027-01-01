package app.music.data.local

import app.music.domain.ListeningEvent
import kotlinx.datetime.Clock

data class PendingEventRecord(
    val id: Long,
    val trackId: String,
    val eventType: String,
    val listenPercent: Int,
    val occurredAt: String,
    val createdAt: Long,
    val recommendationId: String? = null,
)

/**
 * Persistent offline queue for listening events. Rows stay in the queue until
 * the sync manager deletes them after a successful batch upload.
 */
interface EventQueue {
    fun enqueue(
        event: ListeningEvent,
        createdAt: Long = Clock.System.now().toEpochMilliseconds(),
    )

    fun selectBatch(limit: Int): List<PendingEventRecord>
    fun deleteByIds(ids: Collection<Long>)
    fun count(): Int
}
