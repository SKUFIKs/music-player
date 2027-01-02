package postgres

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"music-player-backend/internal/domain"
)

var _ interface {
	AdminOverview(ctx context.Context, days int, now time.Time) (domain.AdminOverview, error)
	ListInvites(ctx context.Context, limit, offset int, now time.Time) (domain.AdminInvitePage, error)
	AdminListeningEvents(
		ctx context.Context,
		filter domain.AdminListeningEventFilter,
		now time.Time,
	) (domain.AdminListeningEventPage, error)
	StreamAdminListeningExport(
		ctx context.Context,
		days int,
		now time.Time,
		emit func(domain.AdminListeningExportRow) error,
	) error
	StreamAdminRecommendationExport(
		ctx context.Context,
		days int,
		now time.Time,
		emit func(domain.AdminRecommendationExportRow) error,
	) error
} = (*Store)(nil)

// AdminOverview aggregates listening analytics for the UTC calendar-day
// period ending at now.
func (s *Store) AdminOverview(
	ctx context.Context,
	days int,
	now time.Time,
) (domain.AdminOverview, error) {
	if err := domain.ValidateAdminDays(days); err != nil {
		return domain.AdminOverview{}, err
	}

	now = now.UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	from := today.AddDate(0, 0, -(days - 1))
	to := now

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{
		IsoLevel:   pgx.RepeatableRead,
		AccessMode: pgx.ReadOnly,
	})
	if err != nil {
		return domain.AdminOverview{}, fmt.Errorf("begin admin overview transaction: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	overview := domain.AdminOverview{
		GeneratedAt: now,
		Period: domain.AdminPeriod{
			Days: days,
			From: from,
			To:   to,
		},
		Daily:      make([]domain.AdminDailyStat, 0, days),
		Hourly:     make([]domain.AdminHourlyStat, 0, 24),
		EventTypes: make([]domain.AdminEventTypeStat, 0, 6),
		TopTracks:  make([]domain.AdminTopTrack, 0),
		TopArtists: make([]domain.AdminTopArtist, 0),
	}

	if err := tx.QueryRow(ctx, `
		SELECT
			(SELECT count(*) FROM users),
			(SELECT count(*) FROM users WHERE created_at >= $1 AND created_at <= $2),
			(SELECT count(*) FROM tracks),
			(SELECT count(*) FROM playlists)
	`, from, to).Scan(
		&overview.Summary.TotalUsers,
		&overview.Summary.NewUsers,
		&overview.Summary.TotalTracks,
		&overview.Summary.TotalPlaylists,
	); err != nil {
		return domain.AdminOverview{}, fmt.Errorf("query admin overview inventory: %w", err)
	}

	if err := tx.QueryRow(ctx, `
		SELECT
			count(*),
			count(*) FILTER (WHERE e.event_type = 'play_complete'),
			count(*) FILTER (WHERE e.event_type = 'skip'),
			count(*) FILTER (WHERE e.event_type = 'repeat'),
			count(*) FILTER (WHERE e.event_type = 'like'),
			count(*) FILTER (WHERE e.event_type = 'dislike'),
			count(DISTINCT e.user_id),
			COALESCE(SUM(
				CASE
					WHEN e.event_type IN ('play_complete', 'skip', 'repeat')
					THEN t.duration_sec::double precision * e.listen_percent / 100.0::double precision
					ELSE 0
				END
			), 0)::double precision / 60.0::double precision
		FROM listening_events e
		JOIN tracks t ON t.id = e.track_id
		WHERE e.created_at >= $1 AND e.created_at <= $2
	`, from, to).Scan(
		&overview.Summary.TotalEvents,
		&overview.Summary.PlayComplete,
		&overview.Summary.Skips,
		&overview.Summary.Repeats,
		&overview.Summary.Likes,
		&overview.Summary.Dislikes,
		&overview.Summary.ActiveListeners,
		&overview.Summary.ListeningMinutes,
	); err != nil {
		return domain.AdminOverview{}, fmt.Errorf("query admin overview events: %w", err)
	}

	denominator := overview.Summary.PlayComplete + overview.Summary.Skips
	if denominator > 0 {
		overview.Summary.CompletionRate = float64(overview.Summary.PlayComplete) / float64(denominator)
		overview.Summary.SkipRate = float64(overview.Summary.Skips) / float64(denominator)
	}

	if err := s.loadAdminDaily(ctx, tx, from, to, &overview); err != nil {
		return domain.AdminOverview{}, err
	}
	if err := s.loadAdminEventTypes(ctx, tx, from, to, overview.Summary.TotalEvents, &overview); err != nil {
		return domain.AdminOverview{}, err
	}
	if err := s.loadAdminTopTracks(ctx, tx, from, to, &overview); err != nil {
		return domain.AdminOverview{}, err
	}
	if err := s.loadAdminHourly(ctx, tx, from, to, &overview); err != nil {
		return domain.AdminOverview{}, err
	}
	if err := s.loadAdminTopArtists(ctx, tx, from, to, &overview); err != nil {
		return domain.AdminOverview{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return domain.AdminOverview{}, fmt.Errorf("commit admin overview transaction: %w", err)
	}
	return overview, nil
}

func (s *Store) loadAdminDaily(
	ctx context.Context,
	tx pgx.Tx,
	from, to time.Time,
	overview *domain.AdminOverview,
) error {
	rows, err := tx.Query(ctx, `
		WITH day_series AS (
			SELECT generate_series(
				(($1::timestamptz AT TIME ZONE 'UTC')::date),
				(($2::timestamptz AT TIME ZONE 'UTC')::date),
				interval '1 day'
			)::date AS day
		),
		daily AS (
			SELECT
				(e.created_at AT TIME ZONE 'UTC')::date AS day,
				count(*) AS events,
				count(DISTINCT e.user_id) AS active_listeners,
				count(*) FILTER (WHERE e.event_type = 'play_complete') AS play_complete,
				count(*) FILTER (WHERE e.event_type = 'skip') AS skips,
				count(*) FILTER (WHERE e.event_type = 'repeat') AS repeats,
				count(*) FILTER (WHERE e.event_type = 'like') AS likes,
				count(*) FILTER (WHERE e.event_type = 'dislike') AS dislikes,
				COALESCE(SUM(
					CASE
						WHEN e.event_type IN ('play_complete', 'skip', 'repeat')
						THEN t.duration_sec::double precision * e.listen_percent / 100.0::double precision
						ELSE 0
					END
				), 0)::double precision / 60.0::double precision AS listening_minutes
			FROM listening_events e
			JOIN tracks t ON t.id = e.track_id
			WHERE e.created_at >= $1 AND e.created_at <= $2
			GROUP BY 1
		)
		SELECT
			to_char(ds.day, 'YYYY-MM-DD'),
			COALESCE(d.events, 0),
			COALESCE(d.active_listeners, 0),
			COALESCE(d.play_complete, 0),
			COALESCE(d.skips, 0),
			COALESCE(d.repeats, 0),
			COALESCE(d.likes, 0),
			COALESCE(d.dislikes, 0),
			COALESCE(d.listening_minutes, 0)::double precision
		FROM day_series ds
		LEFT JOIN daily d ON d.day = ds.day
		ORDER BY ds.day ASC
	`, from, to)
	if err != nil {
		return fmt.Errorf("query admin overview daily: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var item domain.AdminDailyStat
		if err := rows.Scan(
			&item.Date,
			&item.Events,
			&item.ActiveListeners,
			&item.PlayComplete,
			&item.Skips,
			&item.Repeats,
			&item.Likes,
			&item.Dislikes,
			&item.ListeningMinutes,
		); err != nil {
			return fmt.Errorf("scan admin overview daily: %w", err)
		}
		overview.Daily = append(overview.Daily, item)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate admin overview daily: %w", err)
	}
	return nil
}

func (s *Store) loadAdminHourly(
	ctx context.Context,
	tx pgx.Tx,
	from, to time.Time,
	overview *domain.AdminOverview,
) error {
	rows, err := tx.Query(ctx, `
		WITH hours AS (
			SELECT generate_series(0, 23) AS hour
		),
		hourly AS (
			SELECT
				EXTRACT(HOUR FROM e.created_at AT TIME ZONE 'UTC')::int AS hour,
				count(*) AS events,
				count(DISTINCT e.user_id) AS active_listeners,
				COALESCE(SUM(
					CASE
						WHEN e.event_type IN ('play_complete', 'skip', 'repeat')
						THEN t.duration_sec::double precision * e.listen_percent / 100.0::double precision
						ELSE 0
					END
				), 0)::double precision / 60.0::double precision AS listening_minutes
			FROM listening_events e
			JOIN tracks t ON t.id = e.track_id
			WHERE e.created_at >= $1 AND e.created_at <= $2
			GROUP BY 1
		)
		SELECT
			h.hour,
			COALESCE(hr.events, 0),
			COALESCE(hr.active_listeners, 0),
			COALESCE(hr.listening_minutes, 0)::double precision
		FROM hours h
		LEFT JOIN hourly hr ON hr.hour = h.hour
		ORDER BY h.hour ASC
	`, from, to)
	if err != nil {
		return fmt.Errorf("query admin overview hourly: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var item domain.AdminHourlyStat
		if err := rows.Scan(
			&item.Hour,
			&item.Events,
			&item.ActiveListeners,
			&item.ListeningMinutes,
		); err != nil {
			return fmt.Errorf("scan admin overview hourly: %w", err)
		}
		overview.Hourly = append(overview.Hourly, item)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate admin overview hourly: %w", err)
	}
	return nil
}

func (s *Store) loadAdminTopArtists(
	ctx context.Context,
	tx pgx.Tx,
	from, to time.Time,
	overview *domain.AdminOverview,
) error {
	rows, err := tx.Query(ctx, `
		SELECT
			MIN(t.artist) AS artist,
			count(*) AS events,
			count(*) FILTER (WHERE e.event_type = 'play_complete') AS play_complete,
			count(*) FILTER (WHERE e.event_type = 'skip') AS skips,
			count(DISTINCT e.user_id) AS unique_listeners,
			COALESCE(SUM(
				CASE
					WHEN e.event_type IN ('play_complete', 'skip', 'repeat')
					THEN t.duration_sec::double precision * e.listen_percent / 100.0::double precision
					ELSE 0
				END
			), 0)::double precision / 60.0::double precision AS listening_minutes
		FROM listening_events e
		JOIN tracks t ON t.id = e.track_id
		WHERE e.created_at >= $1 AND e.created_at <= $2
		GROUP BY LOWER(BTRIM(t.artist))
		ORDER BY play_complete DESC, skips ASC, events DESC, artist ASC
		LIMIT 10
	`, from, to)
	if err != nil {
		return fmt.Errorf("query admin overview top artists: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var item domain.AdminTopArtist
		if err := rows.Scan(
			&item.Artist,
			&item.Events,
			&item.PlayComplete,
			&item.Skips,
			&item.UniqueListeners,
			&item.ListeningMinutes,
		); err != nil {
			return fmt.Errorf("scan admin overview top artist: %w", err)
		}
		overview.TopArtists = append(overview.TopArtists, item)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate admin overview top artists: %w", err)
	}
	return nil
}

func (s *Store) loadAdminEventTypes(
	ctx context.Context,
	tx pgx.Tx,
	from, to time.Time,
	totalEvents int,
	overview *domain.AdminOverview,
) error {
	rows, err := tx.Query(ctx, `
		SELECT event_type, count(*)
		FROM listening_events
		WHERE created_at >= $1 AND created_at <= $2
		GROUP BY event_type
	`, from, to)
	if err != nil {
		return fmt.Errorf("query admin overview event types: %w", err)
	}
	defer rows.Close()

	counts := make(map[string]int)
	for rows.Next() {
		var (
			eventType string
			count     int
		)
		if err := rows.Scan(&eventType, &count); err != nil {
			return fmt.Errorf("scan admin overview event type: %w", err)
		}
		counts[eventType] = count
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate admin overview event types: %w", err)
	}

	order := []domain.EventType{
		domain.EventPlayComplete,
		domain.EventSkip,
		domain.EventRepeat,
		domain.EventLike,
		domain.EventDislike,
		domain.EventAddToPlaylist,
	}
	for _, eventType := range order {
		count := counts[string(eventType)]
		share := 0.0
		if totalEvents > 0 {
			share = float64(count) / float64(totalEvents)
		}
		overview.EventTypes = append(overview.EventTypes, domain.AdminEventTypeStat{
			EventType: eventType,
			Count:     count,
			Share:     share,
		})
	}
	return nil
}

func (s *Store) loadAdminTopTracks(
	ctx context.Context,
	tx pgx.Tx,
	from, to time.Time,
	overview *domain.AdminOverview,
) error {
	rows, err := tx.Query(ctx, `
		SELECT
			t.id,
			t.artist,
			t.title,
			count(*) AS events,
			count(*) FILTER (WHERE e.event_type = 'play_complete') AS play_complete,
			count(*) FILTER (WHERE e.event_type = 'skip') AS skips,
			count(*) FILTER (WHERE e.event_type = 'repeat') AS repeats,
			count(*) FILTER (WHERE e.event_type = 'like') AS likes,
			count(*) FILTER (WHERE e.event_type = 'dislike') AS dislikes,
			count(DISTINCT e.user_id) AS unique_listeners,
			COALESCE(SUM(
				CASE
					WHEN e.event_type IN ('play_complete', 'skip', 'repeat')
					THEN t.duration_sec::double precision * e.listen_percent / 100.0::double precision
					ELSE 0
				END
			), 0)::double precision / 60.0::double precision AS listening_minutes
		FROM listening_events e
		JOIN tracks t ON t.id = e.track_id
		WHERE e.created_at >= $1 AND e.created_at <= $2
		GROUP BY t.id, t.artist, t.title
		ORDER BY play_complete DESC, skips ASC, events DESC, t.artist ASC, t.title ASC, t.id ASC
		LIMIT 10
	`, from, to)
	if err != nil {
		return fmt.Errorf("query admin overview top tracks: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var item domain.AdminTopTrack
		if err := rows.Scan(
			&item.TrackID,
			&item.Artist,
			&item.Title,
			&item.Events,
			&item.PlayComplete,
			&item.Skips,
			&item.Repeats,
			&item.Likes,
			&item.Dislikes,
			&item.UniqueListeners,
			&item.ListeningMinutes,
		); err != nil {
			return fmt.Errorf("scan admin overview top track: %w", err)
		}
		overview.TopTracks = append(overview.TopTracks, item)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate admin overview top tracks: %w", err)
	}
	return nil
}

// ListInvites returns invite codes ordered by creation time descending with
// status evaluated against the supplied UTC instant.
func (s *Store) ListInvites(
	ctx context.Context,
	limit, offset int,
	now time.Time,
) (domain.AdminInvitePage, error) {
	if err := domain.ValidateAdminInvitePagination(limit, offset); err != nil {
		return domain.AdminInvitePage{}, err
	}
	now = now.UTC()

	page := domain.AdminInvitePage{
		Items:  make([]domain.AdminInviteItem, 0),
		Limit:  limit,
		Offset: offset,
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{
		IsoLevel:   pgx.RepeatableRead,
		AccessMode: pgx.ReadOnly,
	})
	if err != nil {
		return domain.AdminInvitePage{}, fmt.Errorf("begin admin invites transaction: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	if err := tx.QueryRow(ctx, `SELECT count(*) FROM invite_codes`).Scan(&page.Total); err != nil {
		return domain.AdminInvitePage{}, fmt.Errorf("count invite codes: %w", err)
	}

	rows, err := tx.Query(ctx, `
		SELECT
			ic.code,
			CASE
				WHEN ic.used_at IS NOT NULL THEN 'used'
				WHEN ic.expires_at <= $1 THEN 'expired'
				ELSE 'active'
			END AS status,
			COALESCE(cu.username, '') AS created_by_username,
			uu.username AS used_by_username,
			ic.expires_at,
			ic.used_at,
			ic.created_at
		FROM invite_codes ic
		LEFT JOIN users cu ON cu.id = ic.created_by
		LEFT JOIN users uu ON uu.id = ic.used_by
		ORDER BY ic.created_at DESC, ic.code DESC
		LIMIT $2 OFFSET $3
	`, now, limit, offset)
	if err != nil {
		return domain.AdminInvitePage{}, fmt.Errorf("list invite codes: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var item domain.AdminInviteItem
		if err := rows.Scan(
			&item.Code,
			&item.Status,
			&item.CreatedByUsername,
			&item.UsedByUsername,
			&item.ExpiresAt,
			&item.UsedAt,
			&item.CreatedAt,
		); err != nil {
			return domain.AdminInvitePage{}, fmt.Errorf("scan invite code: %w", err)
		}
		item.ExpiresAt = item.ExpiresAt.UTC()
		item.CreatedAt = item.CreatedAt.UTC()
		if item.UsedAt != nil {
			usedAt := item.UsedAt.UTC()
			item.UsedAt = &usedAt
		}
		page.Items = append(page.Items, item)
	}
	if err := rows.Err(); err != nil {
		return domain.AdminInvitePage{}, fmt.Errorf("iterate invite codes: %w", err)
	}
	rows.Close()

	if err := tx.Commit(ctx); err != nil {
		return domain.AdminInvitePage{}, fmt.Errorf("commit admin invites transaction: %w", err)
	}
	return page, nil
}

// AdminListeningEvents returns a filtered, newest-first page of raw listening
// events for the admin dashboard.
func (s *Store) AdminListeningEvents(
	ctx context.Context,
	filter domain.AdminListeningEventFilter,
	now time.Time,
) (domain.AdminListeningEventPage, error) {
	filter = filter.Normalize()
	if err := filter.Validate(); err != nil {
		return domain.AdminListeningEventPage{}, err
	}
	now = now.UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	from := today.AddDate(0, 0, -(filter.Days - 1))
	searchPattern := ""
	if filter.Search != "" {
		searchPattern = "%" + escapeLikePattern(filter.Search) + "%"
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{
		IsoLevel:   pgx.RepeatableRead,
		AccessMode: pgx.ReadOnly,
	})
	if err != nil {
		return domain.AdminListeningEventPage{}, fmt.Errorf("begin admin listening events transaction: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	where := `
		FROM listening_events e
		JOIN users u ON u.id = e.user_id
		JOIN tracks t ON t.id = e.track_id
		WHERE e.created_at >= $1 AND e.created_at <= $2
		  AND ($3 = '' OR e.event_type = $3)
		  AND (
			$4 = ''
			OR u.username ILIKE $4 ESCAPE '\'
			OR t.artist ILIKE $4 ESCAPE '\'
			OR t.title ILIKE $4 ESCAPE '\'
		  )
	`
	page := domain.AdminListeningEventPage{
		Items:  make([]domain.AdminListeningEvent, 0),
		Limit:  filter.Limit,
		Offset: filter.Offset,
	}
	if err := tx.QueryRow(ctx, `SELECT count(*) `+where,
		from, now, filter.EventType, searchPattern,
	).Scan(&page.Total); err != nil {
		return domain.AdminListeningEventPage{}, fmt.Errorf("count admin listening events: %w", err)
	}

	rows, err := tx.Query(ctx, `
		SELECT
			e.id,
			e.created_at,
			e.user_id,
			u.username,
			e.track_id,
			t.artist,
			t.title,
			e.event_type,
			e.listen_percent,
			e.recommendation_id
	`+where+`
		ORDER BY e.created_at DESC, e.id DESC
		LIMIT $5 OFFSET $6
	`, from, now, filter.EventType, searchPattern, filter.Limit, filter.Offset)
	if err != nil {
		return domain.AdminListeningEventPage{}, fmt.Errorf("query admin listening events: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var (
			item      domain.AdminListeningEvent
			eventType string
		)
		if err := rows.Scan(
			&item.ID,
			&item.CreatedAt,
			&item.UserID,
			&item.Username,
			&item.TrackID,
			&item.Artist,
			&item.Title,
			&eventType,
			&item.ListenPercent,
			&item.RecommendationID,
		); err != nil {
			return domain.AdminListeningEventPage{}, fmt.Errorf("scan admin listening event: %w", err)
		}
		item.EventType = domain.EventType(eventType)
		item.CreatedAt = item.CreatedAt.UTC()
		page.Items = append(page.Items, item)
	}
	if err := rows.Err(); err != nil {
		return domain.AdminListeningEventPage{}, fmt.Errorf("iterate admin listening events: %w", err)
	}
	rows.Close()

	if err := tx.Commit(ctx); err != nil {
		return domain.AdminListeningEventPage{}, fmt.Errorf("commit admin listening events transaction: %w", err)
	}
	return page, nil
}

// StreamAdminListeningExport emits listening events for the requested UTC
// calendar-day period in newest-first order.
func (s *Store) StreamAdminListeningExport(
	ctx context.Context,
	days int,
	now time.Time,
	emit func(domain.AdminListeningExportRow) error,
) error {
	if err := domain.ValidateAdminDays(days); err != nil {
		return err
	}
	if emit == nil {
		return fmt.Errorf("emit callback is required")
	}
	now = now.UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	from := today.AddDate(0, 0, -(days - 1))

	rows, err := s.pool.Query(ctx, `
		SELECT
			e.id,
			e.created_at,
			e.user_id,
			u.username,
			e.track_id,
			t.artist,
			t.title,
			e.event_type,
			e.listen_percent,
			e.recommendation_id
		FROM listening_events e
		JOIN users u ON u.id = e.user_id
		JOIN tracks t ON t.id = e.track_id
		WHERE e.created_at >= $1 AND e.created_at <= $2
		ORDER BY e.created_at DESC, e.id DESC
	`, from, now)
	if err != nil {
		return fmt.Errorf("query admin listening export: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var (
			row       domain.AdminListeningExportRow
			eventType string
		)
		if err := rows.Scan(
			&row.EventID,
			&row.CreatedAt,
			&row.UserID,
			&row.Username,
			&row.TrackID,
			&row.Artist,
			&row.Title,
			&eventType,
			&row.ListenPercent,
			&row.RecommendationID,
		); err != nil {
			return fmt.Errorf("scan admin listening export row: %w", err)
		}
		row.EventType = domain.EventType(eventType)
		row.CreatedAt = row.CreatedAt.UTC()
		if err := emit(row); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate admin listening export: %w", err)
	}
	return nil
}

// StreamAdminRecommendationExport emits recommendation impressions joined
// with their attributed outcome counts.
func (s *Store) StreamAdminRecommendationExport(
	ctx context.Context,
	days int,
	now time.Time,
	emit func(domain.AdminRecommendationExportRow) error,
) error {
	if err := domain.ValidateRecoStatsDays(days); err != nil {
		return err
	}
	if emit == nil {
		return fmt.Errorf("emit callback is required")
	}
	now = now.UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	from := today.AddDate(0, 0, -(days - 1))

	rows, err := s.pool.Query(ctx, `
		WITH imps AS (
			SELECT *
			FROM recommendation_impressions
			WHERE shown_at >= $1 AND shown_at <= $2
		),
		outcomes AS (
			SELECT
				e.recommendation_id,
				count(*) FILTER (WHERE e.event_type = 'play_complete')::int AS play_complete,
				count(*) FILTER (WHERE e.event_type = 'skip')::int AS skips,
				count(*) FILTER (WHERE e.event_type = 'like')::int AS likes,
				count(*) FILTER (WHERE e.event_type = 'dislike')::int AS dislikes
			FROM imps i
			JOIN listening_events e ON e.recommendation_id = i.id
			WHERE e.created_at >= $1 AND e.created_at <= $2
			GROUP BY e.recommendation_id
		)
		SELECT
			i.shown_at,
			i.user_id,
			COALESCE(u.username, ''),
			i.id,
			i.batch_id,
			i.track_id,
			i.artist,
			i.title,
			i.source_bucket,
			i.graph_provider,
			i.rank_position,
			i.predicted_score,
			COALESCE(o.play_complete, 0),
			COALESCE(o.skips, 0),
			COALESCE(o.likes, 0),
			COALESCE(o.dislikes, 0)
		FROM imps i
		LEFT JOIN users u ON u.id = i.user_id
		LEFT JOIN outcomes o ON o.recommendation_id = i.id
		ORDER BY i.shown_at DESC, i.id DESC
	`, from, now)
	if err != nil {
		return fmt.Errorf("query admin recommendation export: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var (
			row           domain.AdminRecommendationExportRow
			sourceBucket  string
			graphProvider string
		)
		if err := rows.Scan(
			&row.ShownAt,
			&row.UserID,
			&row.Username,
			&row.RecommendationID,
			&row.BatchID,
			&row.TrackID,
			&row.Artist,
			&row.Title,
			&sourceBucket,
			&graphProvider,
			&row.RankPosition,
			&row.PredictedScore,
			&row.PlayComplete,
			&row.Skips,
			&row.Likes,
			&row.Dislikes,
		); err != nil {
			return fmt.Errorf("scan admin recommendation export row: %w", err)
		}
		row.ShownAt = row.ShownAt.UTC()
		row.SourceBucket = domain.RecoBucket(sourceBucket)
		row.GraphProvider = domain.RecoProvider(graphProvider)
		if err := emit(row); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate admin recommendation export: %w", err)
	}
	return nil
}

func escapeLikePattern(value string) string {
	replacer := strings.NewReplacer(
		`\`, `\\`,
		`%`, `\%`,
		`_`, `\_`,
	)
	return replacer.Replace(value)
}
