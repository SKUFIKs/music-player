package app.music.data.local

import app.music.db.MusicDatabase
import app.music.domain.ListeningEvent

class SqlDelightEventQueue(
    private val database: MusicDatabase,
) : EventQueue {

    override fun enqueue(event: ListeningEvent, createdAt: Long) {
        database.pendingEventQueries.insertEvent(
            track_id = event.trackId,
            event_type = event.eventType,
            listen_percent = event.listenPercent.toLong(),
            occurred_at = event.occurredAt,
            created_at = createdAt,
            recommendation_id = event.recommendationId?.takeIf { it.isNotBlank() },
        )
    }

    override fun selectBatch(limit: Int): List<PendingEventRecord> {
        if (limit <= 0) return emptyList()
        return database.pendingEventQueries
            .selectBatch(limit.toLong())
            .executeAsList()
            .map { row ->
                PendingEventRecord(
                    id = row.id,
                    trackId = row.track_id,
                    eventType = row.event_type,
                    listenPercent = row.listen_percent.toInt(),
                    occurredAt = row.occurred_at,
                    createdAt = row.created_at,
                    recommendationId = row.recommendation_id,
                )
            }
    }

    override fun deleteByIds(ids: Collection<Long>) {
        if (ids.isEmpty()) return
        database.pendingEventQueries.deleteByIds(ids.toList())
    }

    override fun count(): Int =
        database.pendingEventQueries.countEvents().executeAsOne().toInt()
}
