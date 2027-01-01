package app.music.ui.screens

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.AccessTime
import androidx.compose.material.icons.rounded.Add
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material.icons.rounded.CheckCircle
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material.icons.rounded.ContentCopy
import androidx.compose.material.icons.rounded.GraphicEq
import androidx.compose.material.icons.rounded.Headphones
import androidx.compose.material.icons.rounded.Info
import androidx.compose.material.icons.rounded.Key
import androidx.compose.material.icons.rounded.LibraryMusic
import androidx.compose.material.icons.rounded.People
import androidx.compose.material.icons.rounded.PersonAdd
import androidx.compose.material.icons.rounded.PlayCircle
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.Repeat
import androidx.compose.material.icons.rounded.SkipNext
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.FilterChip
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LocalContentColor
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedCard
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import app.music.domain.AdminInvite
import app.music.domain.AdminOverview
import app.music.domain.AdminSummary
import app.music.domain.DailyListeningStat
import app.music.domain.InviteStatuses
import app.music.domain.ListeningEventTypeStat
import app.music.domain.TopTrackStat
import app.music.ui.ADMIN_INVITE_DURATION_OPTIONS
import app.music.ui.ADMIN_PERIOD_OPTIONS
import app.music.ui.AdminUiState
import app.music.ui.AppUiState
import app.music.ui.AppViewModel
import app.music.ui.components.EmptyPane
import app.music.ui.components.InlineNoticeBanner
import kotlin.math.roundToInt

@Composable
fun AdminScreen(
    uiState: AppUiState,
    viewModel: AppViewModel,
) {
    val admin = uiState.admin

    Column(
        modifier = Modifier
            .fillMaxSize()
            .verticalScroll(rememberScrollState())
            .padding(horizontal = 16.dp),
    ) {
        Spacer(Modifier.height(8.dp))
        AdminHeader(
            admin = admin,
            onRefresh = viewModel::refreshAdmin,
        )
        Spacer(Modifier.height(14.dp))
        PeriodSelector(
            selectedDays = admin.selectedDays,
            onSelect = viewModel::selectAdminPeriod,
        )
        Spacer(Modifier.height(20.dp))
        OverviewSection(
            admin = admin,
            onRetry = viewModel::retryAdminOverview,
        )
        Spacer(Modifier.height(24.dp))
        CreateInviteSection(
            admin = admin,
            onDurationChange = viewModel::onInviteDurationHoursChange,
            onCreate = viewModel::createInvite,
            onDismissCreated = viewModel::dismissCreatedInvite,
        )
        Spacer(Modifier.height(24.dp))
        InviteHistorySection(
            admin = admin,
            onRetry = viewModel::retryAdminInvites,
            onLoadMore = viewModel::loadMoreAdminInvites,
        )
        Spacer(Modifier.height(24.dp))
    }
}

@Composable
private fun AdminHeader(
    admin: AdminUiState,
    onRefresh: () -> Unit,
) {
    val isRefreshing = admin.isOverviewRefreshing || admin.isInvitesLoading
    Row(
        modifier = Modifier.fillMaxWidth(),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Column(
            modifier = Modifier.weight(1f),
            verticalArrangement = Arrangement.spacedBy(2.dp),
        ) {
            Text(
                text = "Админка",
                style = MaterialTheme.typography.headlineSmall,
                fontWeight = FontWeight.Bold,
            )
            Text(
                text = "Мониторинг прослушиваний и приглашений",
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            admin.overview?.let { overview ->
                Text(
                    text = "Данные на ${formatTimestamp(overview.generatedAt)}",
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }
        IconButton(
            onClick = onRefresh,
            enabled = !isRefreshing,
        ) {
            if (isRefreshing) {
                CircularProgressIndicator(
                    modifier = Modifier.size(20.dp),
                    strokeWidth = 2.dp,
                )
            } else {
                Icon(
                    imageVector = Icons.Rounded.Refresh,
                    contentDescription = "Обновить данные",
                )
            }
        }
    }
}

@Composable
private fun PeriodSelector(
    selectedDays: Int,
    onSelect: (Int) -> Unit,
) {
    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
        Text(
            text = "Период",
            style = MaterialTheme.typography.labelLarge,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            ADMIN_PERIOD_OPTIONS.forEach { days ->
                FilterChip(
                    selected = selectedDays == days,
                    onClick = { onSelect(days) },
                    label = { Text(periodLabel(days)) },
                    modifier = Modifier.weight(1f),
                )
            }
        }
    }
}

@Composable
private fun OverviewSection(
    admin: AdminUiState,
    onRetry: () -> Unit,
) {
    val overview = admin.overview
    Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            SectionTitle(
                text = "Обзор прослушиваний",
                modifier = Modifier.weight(1f),
            )
            if (admin.isOverviewRefreshing) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    CircularProgressIndicator(
                        modifier = Modifier.size(14.dp),
                        strokeWidth = 2.dp,
                    )
                    Text(
                        text = "Обновляем…",
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
            }
        }

        when {
            overview == null -> {
                if (admin.overviewError != null) {
                    InlineNoticeBanner(
                        message = admin.overviewError,
                        isError = true,
                        onRetry = onRetry,
                        retryEnabled = !admin.isOverviewLoading,
                    )
                }
                if (admin.isOverviewLoading || admin.overviewError == null) {
                    OverviewLoadingCard()
                }
            }

            else -> {
                if (admin.overviewError != null) {
                    InlineNoticeBanner(
                        message = admin.overviewError,
                        isError = true,
                        onRetry = onRetry,
                        retryEnabled = !admin.isOverviewRefreshing && !admin.isOverviewLoading,
                    )
                }
                OverviewContent(overview = overview)
            }
        }
    }
}

@Composable
private fun OverviewLoadingCard() {
    OutlinedCard(modifier = Modifier.fillMaxWidth()) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 16.dp, vertical = 28.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            CircularProgressIndicator(
                modifier = Modifier.size(32.dp),
                strokeWidth = 3.dp,
            )
            Text(
                text = "Загружаем статистику…",
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}

@Composable
private fun OverviewContent(overview: AdminOverview) {
    val summary = overview.summary
    Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
        MetricRow {
            MetricCard(
                label = "Активные слушатели",
                value = summary.activeListeners.toString(),
                supporting = "за выбранный период",
                icon = Icons.Rounded.Headphones,
                modifier = Modifier.weight(1f).fillMaxHeight(),
            )
            MetricCard(
                label = "События",
                value = summary.totalEvents.toString(),
                supporting = "всего за период",
                icon = Icons.Rounded.GraphicEq,
                modifier = Modifier.weight(1f).fillMaxHeight(),
            )
        }
        MetricRow {
            MetricCard(
                label = "Завершено",
                value = summary.playComplete.toString(),
                supporting = "доля ${formatPercent(summary.completionRate)}",
                icon = Icons.Rounded.PlayCircle,
                modifier = Modifier.weight(1f).fillMaxHeight(),
            )
            MetricCard(
                label = "Пропуски",
                value = summary.skips.toString(),
                supporting = "доля ${formatPercent(summary.skipRate)}",
                icon = Icons.Rounded.SkipNext,
                modifier = Modifier.weight(1f).fillMaxHeight(),
            )
        }
        MetricRow {
            MetricCard(
                label = "Время прослушивания",
                value = formatMinutes(summary.listeningMinutes),
                supporting = "оценочно",
                icon = Icons.Rounded.AccessTime,
                modifier = Modifier.weight(1f).fillMaxHeight(),
            )
            MetricCard(
                label = "Повторы",
                value = summary.repeats.toString(),
                supporting = "за выбранный период",
                icon = Icons.Rounded.Repeat,
                modifier = Modifier.weight(1f).fillMaxHeight(),
            )
        }
        MetricRow {
            MetricCard(
                label = "Новые пользователи",
                value = summary.newUsers.toString(),
                supporting = "за выбранный период",
                icon = Icons.Rounded.PersonAdd,
                modifier = Modifier.weight(1f).fillMaxHeight(),
            )
            MetricCard(
                label = "Всего пользователей",
                value = summary.totalUsers.toString(),
                supporting = "всего в сервисе",
                icon = Icons.Rounded.People,
                modifier = Modifier.weight(1f).fillMaxHeight(),
            )
        }

        CatalogSummaryRow(summary = summary)

        if (summary.totalEvents == 0) {
            Surface(
                modifier = Modifier.fillMaxWidth(),
                shape = RoundedCornerShape(12.dp),
                color = MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.6f),
                contentColor = MaterialTheme.colorScheme.onSurfaceVariant,
            ) {
                Row(
                    modifier = Modifier.padding(horizontal = 14.dp, vertical = 10.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Icon(
                        imageVector = Icons.Rounded.Info,
                        contentDescription = null,
                        modifier = Modifier.size(18.dp),
                    )
                    Text(
                        text = "За выбранный период событий прослушивания пока нет",
                        style = MaterialTheme.typography.bodyMedium,
                    )
                }
            }
        }

        Spacer(Modifier.height(2.dp))
        DailyActivityCard(overview = overview)
        if (overview.eventTypes.isNotEmpty()) {
            EventTypesCard(eventTypes = overview.eventTypes)
        }
        TopTracksSection(topTracks = overview.topTracks)
    }
}

@Composable
private fun MetricRow(content: @Composable RowScope.() -> Unit) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .height(IntrinsicSize.Min),
        horizontalArrangement = Arrangement.spacedBy(10.dp),
        content = content,
    )
}

@Composable
private fun MetricCard(
    label: String,
    value: String,
    supporting: String,
    icon: ImageVector,
    modifier: Modifier = Modifier,
) {
    OutlinedCard(modifier = modifier) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 14.dp, vertical = 12.dp),
            verticalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Text(
                    text = label,
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    maxLines = 2,
                    modifier = Modifier.weight(1f),
                )
                Icon(
                    imageVector = icon,
                    contentDescription = null,
                    tint = MaterialTheme.colorScheme.primary,
                    modifier = Modifier.size(18.dp),
                )
            }
            Text(
                text = value,
                style = MaterialTheme.typography.titleLarge,
                fontWeight = FontWeight.Bold,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            Text(
                text = supporting,
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

@Composable
private fun CatalogSummaryRow(summary: AdminSummary) {
    Surface(
        modifier = Modifier.fillMaxWidth(),
        shape = RoundedCornerShape(12.dp),
        color = MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.5f),
        contentColor = MaterialTheme.colorScheme.onSurfaceVariant,
    ) {
        Text(
            text = buildString {
                append("Каталог: ")
                append(plural(summary.totalTracks, "трек", "трека", "треков"))
                append(" · ")
                append(plural(summary.totalPlaylists, "плейлист", "плейлиста", "плейлистов"))
                append(" · Лайков ")
                append(summary.likes)
                append(" · Дизлайков ")
                append(summary.dislikes)
            },
            style = MaterialTheme.typography.bodySmall,
            modifier = Modifier.padding(horizontal = 14.dp, vertical = 10.dp),
        )
    }
}

@Composable
private fun DailyActivityCard(overview: AdminOverview) {
    val daily = overview.daily
    val maxEvents = daily.maxOfOrNull { it.events } ?: 0
    val totalEvents = daily.sumOf { it.events }
    val startDate = overview.period.from.ifBlank { daily.firstOrNull()?.date.orEmpty() }
    val endDate = overview.period.to.ifBlank { daily.lastOrNull()?.date.orEmpty() }
    val chartDescription = if (daily.isEmpty()) {
        "График активности по дням: нет данных"
    } else {
        "График активности по дням: ${plural(daily.size, "день", "дня", "дней")}, " +
            "максимум $maxEvents событий в день, всего $totalEvents событий"
    }

    OutlinedCard(modifier = Modifier.fillMaxWidth()) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Text(
                    text = "Активность по дням",
                    style = MaterialTheme.typography.titleSmall,
                    fontWeight = FontWeight.SemiBold,
                )
                if (daily.isNotEmpty()) {
                    Text(
                        text = "Максимум за день: $maxEvents событий",
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
            }

            if (daily.isEmpty()) {
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(148.dp),
                    contentAlignment = Alignment.Center,
                ) {
                    Text(
                        text = "Нет данных для графика",
                        style = MaterialTheme.typography.bodyMedium,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        textAlign = TextAlign.Center,
                    )
                }
            } else {
                DailyActivityChart(
                    daily = daily,
                    maxEvents = maxEvents,
                    description = chartDescription,
                )
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                ) {
                    Text(
                        text = formatShortDate(startDate),
                        style = MaterialTheme.typography.labelSmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                    Text(
                        text = "Всего: $totalEvents",
                        style = MaterialTheme.typography.labelSmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                    Text(
                        text = formatShortDate(endDate),
                        style = MaterialTheme.typography.labelSmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
            }
        }
    }
}

@Composable
private fun DailyActivityChart(
    daily: List<DailyListeningStat>,
    maxEvents: Int,
    description: String,
) {
    val primaryColor = MaterialTheme.colorScheme.primary
    val outlineColor = MaterialTheme.colorScheme.outline
    val gridColor = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.18f)

    Canvas(
        modifier = Modifier
            .fillMaxWidth()
            .height(160.dp)
            .semantics { contentDescription = description },
    ) {
        val topInset = 4.dp.toPx()
        val bottomInset = 2.dp.toPx()
        val baselineY = size.height - bottomInset
        val usableHeight = (baselineY - topInset).coerceAtLeast(1f)

        drawLine(
            color = gridColor,
            start = Offset(0f, topInset),
            end = Offset(size.width, topInset),
            strokeWidth = 1.dp.toPx(),
        )

        if (daily.isNotEmpty() && maxEvents > 0) {
            val count = daily.size
            val slot = size.width / count
            val barWidth = minOf(slot * 0.66f, 28.dp.toPx()).coerceAtLeast(1f)
            val highlightedIndex = daily.indexOfLast { it.events > 0 }
            daily.forEachIndexed { index, stat ->
                if (stat.events <= 0) return@forEachIndexed
                val fraction = (stat.events.toFloat() / maxEvents.toFloat()).coerceIn(0f, 1f)
                val barHeight = (usableHeight * fraction).coerceAtLeast(2.dp.toPx())
                val left = index * slot + (slot - barWidth) / 2f
                val barColor = if (index == highlightedIndex) {
                    primaryColor
                } else {
                    primaryColor.copy(alpha = 0.45f)
                }
                drawRoundRect(
                    color = barColor,
                    topLeft = Offset(left, baselineY - barHeight),
                    size = Size(barWidth, barHeight),
                    cornerRadius = CornerRadius(barWidth / 3f, barWidth / 3f),
                )
            }
        }

        drawLine(
            color = outlineColor,
            start = Offset(0f, baselineY),
            end = Offset(size.width, baselineY),
            strokeWidth = 1.dp.toPx(),
        )
    }
}

@Composable
private fun EventTypesCard(eventTypes: List<ListeningEventTypeStat>) {
    OutlinedCard(modifier = Modifier.fillMaxWidth()) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Text(
                text = "Распределение событий",
                style = MaterialTheme.typography.titleSmall,
                fontWeight = FontWeight.SemiBold,
            )
            eventTypes.forEach { stat ->
                val fraction = (if (stat.share.isFinite()) stat.share else 0.0)
                    .coerceIn(0.0, 1.0)
                    .toFloat()
                val barColor = when (stat.eventType) {
                    "play_complete" -> MaterialTheme.colorScheme.primary
                    "skip" -> MaterialTheme.colorScheme.tertiary
                    "repeat" -> MaterialTheme.colorScheme.secondary
                    "like" -> MaterialTheme.colorScheme.primary
                    "dislike" -> MaterialTheme.colorScheme.error
                    else -> MaterialTheme.colorScheme.primary
                }
                Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Text(
                            text = eventTypeLabel(stat.eventType),
                            style = MaterialTheme.typography.bodyMedium,
                            modifier = Modifier.weight(1f),
                        )
                        Text(
                            text = "${stat.count} · ${formatPercent(stat.share)}",
                            style = MaterialTheme.typography.labelMedium,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                    Box(
                        modifier = Modifier
                            .fillMaxWidth()
                            .height(6.dp)
                            .clip(RoundedCornerShape(3.dp))
                            .background(MaterialTheme.colorScheme.surfaceVariant),
                    ) {
                        if (fraction > 0f) {
                            Box(
                                modifier = Modifier
                                    .fillMaxWidth(fraction)
                                    .height(6.dp)
                                    .clip(RoundedCornerShape(3.dp))
                                    .background(barColor),
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun TopTracksSection(topTracks: List<TopTrackStat>) {
    val visibleTracks = topTracks.take(10)
    Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
        SectionTitle(text = "Топ треков")
        if (visibleTracks.isEmpty()) {
            EmptyPane(
                icon = Icons.Rounded.LibraryMusic,
                title = "Пока нет прослушанных треков",
                subtitle = "Данные появятся после первых прослушиваний за выбранный период",
            )
        } else {
            visibleTracks.forEachIndexed { index, track ->
                TopTrackCard(rank = index + 1, track = track)
            }
        }
    }
}

@Composable
private fun TopTrackCard(
    rank: Int,
    track: TopTrackStat,
) {
    OutlinedCard(modifier = Modifier.fillMaxWidth()) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 14.dp, vertical = 12.dp),
            verticalAlignment = Alignment.Top,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Surface(
                shape = CircleShape,
                color = if (rank <= 3) {
                    MaterialTheme.colorScheme.primaryContainer
                } else {
                    MaterialTheme.colorScheme.surfaceVariant
                },
                contentColor = if (rank <= 3) {
                    MaterialTheme.colorScheme.onPrimaryContainer
                } else {
                    MaterialTheme.colorScheme.onSurfaceVariant
                },
                modifier = Modifier.size(30.dp),
            ) {
                Box(contentAlignment = Alignment.Center) {
                    Text(
                        text = rank.toString(),
                        style = MaterialTheme.typography.labelLarge,
                        fontWeight = FontWeight.SemiBold,
                    )
                }
            }
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                Text(
                    text = track.title.ifBlank { "Без названия" },
                    style = MaterialTheme.typography.titleMedium,
                    fontWeight = FontWeight.Bold,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                )
                Text(
                    text = track.artist.ifBlank { "Неизвестный исполнитель" },
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                Spacer(Modifier.height(2.dp))
                Text(
                    text = "Прослушиваний: ${track.playComplete} · Пропусков: ${track.skips} · " +
                        "Слушателей: ${track.uniqueListeners}",
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                if (track.listeningMinutes > 0.0) {
                    Text(
                        text = "Время прослушивания: ${formatMinutes(track.listeningMinutes)}",
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
            }
        }
    }
}

@Composable
private fun CreateInviteSection(
    admin: AdminUiState,
    onDurationChange: (Int) -> Unit,
    onCreate: () -> Unit,
    onDismissCreated: () -> Unit,
) {
    Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
        SectionTitle(text = "Новое приглашение")
        Text(
            text = "Создайте одноразовый код и передайте его новому пользователю для регистрации",
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
            ADMIN_INVITE_DURATION_OPTIONS.chunked(2).forEach { rowOptions ->
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    rowOptions.forEach { hours ->
                        FilterChip(
                            selected = admin.inviteDurationHours == hours,
                            onClick = { onDurationChange(hours) },
                            enabled = !admin.isCreatingInvite,
                            label = { Text(inviteDurationLabel(hours)) },
                            modifier = Modifier.weight(1f),
                        )
                    }
                    if (rowOptions.size == 1) {
                        Spacer(Modifier.weight(1f))
                    }
                }
            }
        }
        Button(
            onClick = onCreate,
            enabled = !admin.isCreatingInvite,
            modifier = Modifier
                .fillMaxWidth()
                .height(52.dp),
            shape = RoundedCornerShape(16.dp),
        ) {
            if (admin.isCreatingInvite) {
                CircularProgressIndicator(
                    modifier = Modifier.size(20.dp),
                    strokeWidth = 2.dp,
                    color = LocalContentColor.current,
                )
                Spacer(Modifier.size(10.dp))
                Text("Создаём…")
            } else {
                Icon(
                    imageVector = Icons.Rounded.Add,
                    contentDescription = null,
                    modifier = Modifier.size(20.dp),
                )
                Spacer(Modifier.size(8.dp))
                Text("Создать приглашение")
            }
        }
        admin.createInviteError?.let { error ->
            InlineNoticeBanner(
                message = error,
                isError = true,
            )
        }
        admin.createdInvite?.let { invite ->
            CreatedInviteCard(
                invite = invite,
                onDismiss = onDismissCreated,
            )
        }
    }
}

@Suppress("DEPRECATION")
@Composable
private fun CreatedInviteCard(
    invite: AdminInvite,
    onDismiss: () -> Unit,
) {
    val clipboardManager = LocalClipboardManager.current
    var copied by remember(invite.code) { mutableStateOf(false) }

    Surface(
        modifier = Modifier.fillMaxWidth(),
        shape = RoundedCornerShape(16.dp),
        color = MaterialTheme.colorScheme.primaryContainer,
        contentColor = MaterialTheme.colorScheme.onPrimaryContainer,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Icon(
                    imageVector = Icons.Rounded.CheckCircle,
                    contentDescription = null,
                    modifier = Modifier.size(22.dp),
                )
                Text(
                    text = "Приглашение создано",
                    style = MaterialTheme.typography.titleMedium,
                    fontWeight = FontWeight.SemiBold,
                    modifier = Modifier.weight(1f),
                )
                IconButton(onClick = onDismiss) {
                    Icon(
                        imageVector = Icons.Rounded.Close,
                        contentDescription = "Скрыть созданное приглашение",
                    )
                }
            }
            Surface(
                modifier = Modifier.fillMaxWidth(),
                shape = RoundedCornerShape(12.dp),
                color = MaterialTheme.colorScheme.surface.copy(alpha = 0.92f),
                contentColor = MaterialTheme.colorScheme.onSurface,
            ) {
                SelectionContainer {
                    Text(
                        text = invite.code,
                        style = MaterialTheme.typography.titleLarge,
                        fontWeight = FontWeight.Bold,
                        fontFamily = FontFamily.Monospace,
                        modifier = Modifier.padding(horizontal = 14.dp, vertical = 12.dp),
                    )
                }
            }
            Text(
                text = "Действует до: ${formatTimestamp(invite.expiresAt)}",
                style = MaterialTheme.typography.bodyMedium,
            )
            Button(
                onClick = {
                    clipboardManager.setText(AnnotatedString(invite.code))
                    copied = true
                },
                modifier = Modifier
                    .fillMaxWidth()
                    .height(48.dp),
                shape = RoundedCornerShape(14.dp),
            ) {
                Icon(
                    imageVector = if (copied) Icons.Rounded.Check else Icons.Rounded.ContentCopy,
                    contentDescription = null,
                    modifier = Modifier.size(18.dp),
                )
                Spacer(Modifier.size(8.dp))
                Text(if (copied) "Скопировано" else "Скопировать код")
            }
        }
    }
}

@Suppress("DEPRECATION")
@Composable
private fun InviteHistorySection(
    admin: AdminUiState,
    onRetry: () -> Unit,
    onLoadMore: () -> Unit,
) {
    val clipboardManager = LocalClipboardManager.current
    var copiedCode by remember { mutableStateOf<String?>(null) }

    Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            SectionTitle(
                text = "Приглашения",
                modifier = Modifier.weight(1f),
            )
            Text(
                text = "${admin.invites.size} из ${admin.invitesTotal}",
                style = MaterialTheme.typography.labelMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }

        admin.invitesError?.let { error ->
            InlineNoticeBanner(
                message = error,
                isError = true,
                onRetry = onRetry,
                retryEnabled = !admin.isInvitesLoading && !admin.isLoadingMoreInvites,
            )
        }

        when {
            admin.invites.isEmpty() &&
                admin.invitesError == null &&
                (admin.isInvitesLoading || !admin.hasLoadedInvites) -> {
                InvitesLoadingRow()
            }

            admin.invites.isEmpty() &&
                admin.hasLoadedInvites &&
                !admin.isInvitesLoading &&
                admin.invitesError == null -> {
                EmptyPane(
                    icon = Icons.Rounded.Key,
                    title = "Приглашений пока нет",
                    subtitle = "Создайте одноразовый код выше — история приглашений появится здесь",
                )
            }
        }

        admin.invites.forEach { invite ->
            InviteCard(
                invite = invite,
                copied = copiedCode == invite.code,
                onCopy = {
                    clipboardManager.setText(AnnotatedString(invite.code))
                    copiedCode = invite.code
                },
            )
        }

        if (admin.hasMoreInvites) {
            OutlinedButton(
                onClick = onLoadMore,
                enabled = !admin.isLoadingMoreInvites && !admin.isInvitesLoading,
                modifier = Modifier
                    .fillMaxWidth()
                    .height(48.dp),
                shape = RoundedCornerShape(14.dp),
            ) {
                if (admin.isLoadingMoreInvites) {
                    CircularProgressIndicator(
                        modifier = Modifier.size(18.dp),
                        strokeWidth = 2.dp,
                        color = LocalContentColor.current,
                    )
                    Spacer(Modifier.size(8.dp))
                }
                Text("Показать ещё")
            }
        }
    }
}

@Composable
private fun InvitesLoadingRow() {
    OutlinedCard(modifier = Modifier.fillMaxWidth()) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 16.dp, vertical = 22.dp),
            horizontalArrangement = Arrangement.Center,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            CircularProgressIndicator(
                modifier = Modifier.size(20.dp),
                strokeWidth = 2.dp,
            )
            Spacer(Modifier.size(10.dp))
            Text(
                text = "Загружаем приглашения…",
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}

@Composable
private fun InviteCard(
    invite: AdminInvite,
    copied: Boolean,
    onCopy: () -> Unit,
) {
    OutlinedCard(modifier = Modifier.fillMaxWidth()) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 14.dp, vertical = 12.dp),
            verticalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Text(
                    text = invite.code,
                    style = MaterialTheme.typography.titleMedium,
                    fontWeight = FontWeight.Bold,
                    fontFamily = FontFamily.Monospace,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                InviteStatusBadge(status = invite.status)
                if (invite.status == InviteStatuses.ACTIVE) {
                    IconButton(onClick = onCopy) {
                        Icon(
                            imageVector = if (copied) Icons.Rounded.Check else Icons.Rounded.ContentCopy,
                            contentDescription = if (copied) {
                                "Код приглашения скопирован"
                            } else {
                                "Скопировать код приглашения"
                            },
                            tint = if (copied) {
                                MaterialTheme.colorScheme.primary
                            } else {
                                MaterialTheme.colorScheme.onSurfaceVariant
                            },
                            modifier = Modifier.size(20.dp),
                        )
                    }
                }
            }

            val details = buildList {
                if (invite.createdByUsername.isNotBlank()) {
                    add("Создал: ${invite.createdByUsername}")
                }
                invite.usedByUsername?.takeIf { it.isNotBlank() }?.let { username ->
                    add("Использовал: $username")
                }
                val usedAt = invite.usedAt?.takeIf { it.isNotBlank() }
                if (invite.status == InviteStatuses.USED && usedAt != null) {
                    add("Использовано: ${formatTimestamp(usedAt)}")
                } else {
                    add("Действует до: ${formatTimestamp(invite.expiresAt)}")
                }
                add("Создано: ${formatTimestamp(invite.createdAt)}")
            }
            details.forEach { line ->
                Text(
                    text = line,
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }
    }
}

@Composable
private fun InviteStatusBadge(status: String) {
    val label: String
    val containerColor: Color
    val contentColor: Color
    when (status) {
        InviteStatuses.ACTIVE -> {
            label = "Активно"
            containerColor = MaterialTheme.colorScheme.primaryContainer
            contentColor = MaterialTheme.colorScheme.onPrimaryContainer
        }

        InviteStatuses.USED -> {
            label = "Использовано"
            containerColor = MaterialTheme.colorScheme.secondaryContainer
            contentColor = MaterialTheme.colorScheme.onSecondaryContainer
        }

        InviteStatuses.EXPIRED -> {
            label = "Истекло"
            containerColor = MaterialTheme.colorScheme.surfaceVariant
            contentColor = MaterialTheme.colorScheme.onSurfaceVariant
        }

        else -> {
            label = status.ifBlank { "—" }
            containerColor = MaterialTheme.colorScheme.surfaceVariant
            contentColor = MaterialTheme.colorScheme.onSurfaceVariant
        }
    }
    Surface(
        shape = RoundedCornerShape(10.dp),
        color = containerColor,
        contentColor = contentColor,
    ) {
        Text(
            text = label,
            style = MaterialTheme.typography.labelSmall,
            fontWeight = FontWeight.Medium,
            maxLines = 1,
            modifier = Modifier.padding(horizontal = 8.dp, vertical = 4.dp),
        )
    }
}

@Composable
private fun SectionTitle(
    text: String,
    modifier: Modifier = Modifier,
) {
    Text(
        text = text,
        style = MaterialTheme.typography.titleMedium,
        fontWeight = FontWeight.SemiBold,
        modifier = modifier,
    )
}

private fun periodLabel(days: Int): String = when (days) {
    7 -> "7 дней"
    30 -> "30 дней"
    90 -> "90 дней"
    else -> "$days дней"
}

private fun inviteDurationLabel(hours: Int): String = when (hours) {
    24 -> "24 часа"
    72 -> "3 дня"
    168 -> "7 дней"
    720 -> "30 дней"
    else -> "$hours ч"
}

private fun eventTypeLabel(eventType: String): String = when (eventType) {
    "play_complete" -> "Полное прослушивание"
    "skip" -> "Пропуск"
    "repeat" -> "Повтор"
    "like" -> "Лайк"
    "dislike" -> "Дизлайк"
    else -> eventType.ifBlank { "Событие" }
}

private fun formatMinutes(minutes: Double): String {
    val safeMinutes = if (minutes.isFinite() && minutes > 0.0) minutes else 0.0
    val totalMinutes = safeMinutes.roundToInt().coerceAtLeast(0)
    val hours = totalMinutes / 60
    val remainingMinutes = totalMinutes % 60
    return if (hours <= 0) {
        "$remainingMinutes мин"
    } else {
        "$hours ч $remainingMinutes мин"
    }
}

private fun formatPercent(rate: Double): String {
    val safeRate = if (rate.isFinite()) rate else 0.0
    return "${(safeRate * 100).roundToInt()}%"
}

private fun formatTimestamp(raw: String): String {
    val value = raw.trim()
    if (value.isEmpty()) return "—"
    if (value.length >= 16 &&
        value[4] == '-' &&
        value[7] == '-' &&
        value[13] == ':' &&
        (value[10] == 'T' || value[10] == 't' || value[10] == ' ')
    ) {
        val year = value.substring(0, 4)
        val month = value.substring(5, 7)
        val day = value.substring(8, 10)
        val hour = value.substring(11, 13)
        val minute = value.substring(14, 16)
        val digitsOnly = listOf(year, month, day, hour, minute).all { part ->
            part.all { it.isDigit() }
        }
        if (digitsOnly) {
            return "$day.$month.$year $hour:$minute UTC"
        }
    }
    return value
}

private fun formatShortDate(raw: String): String {
    val value = raw.trim()
    if (value.isEmpty()) return "—"
    if (value.length >= 10 && value[4] == '-' && value[7] == '-') {
        val year = value.substring(0, 4)
        val month = value.substring(5, 7)
        val day = value.substring(8, 10)
        val digitsOnly = listOf(year, month, day).all { part ->
            part.all { it.isDigit() }
        }
        if (digitsOnly) {
            return "$day.$month"
        }
    }
    return value
}

private fun plural(count: Int, one: String, few: String, many: String): String {
    val safe = count.coerceAtLeast(0)
    val mod100 = safe % 100
    val mod10 = safe % 10
    val word = when {
        mod100 in 11..14 -> many
        mod10 == 1 -> one
        mod10 in 2..4 -> few
        else -> many
    }
    return "$safe $word"
}
