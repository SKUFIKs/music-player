package app.music.ui.screens

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.AutoAwesome
import androidx.compose.material.icons.rounded.Pause
import androidx.compose.material.icons.rounded.PlayArrow
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.FilledIconButton
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedCard
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import app.music.domain.PlaybackStatus
import app.music.domain.RecommendationItem
import app.music.ui.AppUiState
import app.music.ui.AppViewModel
import app.music.ui.components.InlineNoticeBanner
import app.music.ui.components.TrackCover
import app.music.ui.components.TrackDownloadButton
import app.music.ui.components.TrackRow

@Composable
fun WaveScreen(
    uiState: AppUiState,
    viewModel: AppViewModel,
) {
    val wave = uiState.wave
    val playback = uiState.playback
    val currentTrack = playback.currentTrack
    val isActiveWave = wave.isActive && currentTrack != null
    val isPlaying = isActiveWave && playback.isPlaying
    val currentKey = currentTrack?.playbackKey
    val currentItem = wave.current

    LazyColumn(
        modifier = Modifier.fillMaxSize(),
        contentPadding = PaddingValues(horizontal = 16.dp, vertical = 8.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        item(key = "wave-header") {
            Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                Text(
                    text = "Волна",
                    style = MaterialTheme.typography.headlineSmall,
                    fontWeight = FontWeight.Bold,
                )
                Text(
                    text = "Персональные рекомендации, которые продолжаются без остановки",
                    style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }

        item(key = "wave-control") {
            OutlinedCard(modifier = Modifier.fillMaxWidth()) {
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 20.dp, vertical = 22.dp),
                    horizontalAlignment = Alignment.CenterHorizontally,
                    verticalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    Surface(
                        shape = RoundedCornerShape(28.dp),
                        color = MaterialTheme.colorScheme.primaryContainer,
                    ) {
                        Row(
                            modifier = Modifier.padding(horizontal = 14.dp, vertical = 8.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            Icon(
                                imageVector = Icons.Rounded.AutoAwesome,
                                contentDescription = null,
                                modifier = Modifier.size(18.dp),
                                tint = MaterialTheme.colorScheme.onPrimaryContainer,
                            )
                            Text(
                                text = waveSubtitle(wave.isActive, currentItem, wave.coldStart),
                                style = MaterialTheme.typography.labelLarge,
                                color = MaterialTheme.colorScheme.onPrimaryContainer,
                            )
                        }
                    }

                    FilledIconButton(
                        onClick = viewModel::onWavePrimaryClick,
                        enabled = !(wave.isLoading && !wave.isActive),
                        modifier = Modifier.size(96.dp),
                    ) {
                        if (wave.isLoading && !isActiveWave) {
                            CircularProgressIndicator(
                                modifier = Modifier.size(36.dp),
                                strokeWidth = 3.dp,
                                color = MaterialTheme.colorScheme.onPrimary,
                            )
                        } else {
                            Icon(
                                imageVector = if (isPlaying) Icons.Rounded.Pause else Icons.Rounded.PlayArrow,
                                contentDescription = if (isPlaying) "Пауза" else "Запустить волну",
                                modifier = Modifier.size(48.dp),
                            )
                        }
                    }
                    Text(
                        text = when {
                            wave.isLoading && !wave.isActive -> "Подбираем треки…"
                            isPlaying -> "Пауза"
                            isActiveWave && playback.status == PlaybackStatus.PAUSED -> "Продолжить волну"
                            isActiveWave -> "Продолжить"
                            else -> "Запустить волну"
                        },
                        style = MaterialTheme.typography.titleMedium,
                        fontWeight = FontWeight.SemiBold,
                    )
                    if (isActiveWave && playback.status == PlaybackStatus.LOADING) {
                        Text(
                            text = "Загружаем следующий трек…",
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                }
            }
        }

        wave.message?.let { message ->
            item(key = "wave-message") {
                InlineNoticeBanner(
                    message = message,
                    isError = false,
                )
            }
        }

        wave.error?.let { error ->
            item(key = "wave-error") {
                Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    InlineNoticeBanner(
                        message = error,
                        isError = true,
                    )
                    TextButton(
                        onClick = viewModel::retryWave,
                        modifier = Modifier.align(Alignment.End),
                    ) {
                        Text("Повторить")
                    }
                }
            }
        }

        if (wave.isActive && currentTrack != null) {
            item(key = "wave-current") {
                OutlinedCard(modifier = Modifier.fillMaxWidth()) {
                    Column(
                        modifier = Modifier.padding(16.dp),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Text(
                            text = "Сейчас в волне",
                            style = MaterialTheme.typography.labelLarge,
                            color = MaterialTheme.colorScheme.primary,
                        )
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(12.dp),
                        ) {
                            TrackCover(
                                track = currentTrack,
                                modifier = Modifier.size(64.dp),
                                cornerRadius = 14.dp,
                            )
                            Column(modifier = Modifier.weight(1f)) {
                                Text(
                                    text = currentTrack.title.ifBlank { "Без названия" },
                                    style = MaterialTheme.typography.titleMedium,
                                    fontWeight = FontWeight.SemiBold,
                                    maxLines = 2,
                                )
                                Text(
                                    text = currentTrack.artist.ifBlank { "Неизвестный исполнитель" },
                                    style = MaterialTheme.typography.bodyMedium,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    maxLines = 1,
                                )
                                if (currentItem != null) {
                                    Text(
                                        text = "${sourceBucketLabel(currentItem.sourceBucket)} · ${currentItem.graphProvider}",
                                        style = MaterialTheme.typography.bodySmall,
                                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    )
                                }
                            }
                            TrackDownloadButton(
                                download = uiState.downloads.downloadFor(currentTrack),
                                onClick = { viewModel.toggleTrackDownload(currentTrack) },
                            )
                        }
                    }
                }
            }
        }

        if (wave.items.isNotEmpty() || wave.isActive) {
            item(key = "wave-upcoming-title") {
                Text(
                    text = "Далее в волне",
                    style = MaterialTheme.typography.titleMedium,
                    fontWeight = FontWeight.SemiBold,
                    modifier = Modifier.padding(top = 4.dp),
                )
            }
        }

        if (wave.upcoming.isEmpty() && wave.hasLoaded && !wave.isLoading && wave.error == null) {
            item(key = "wave-upcoming-empty") {
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(vertical = 18.dp),
                    contentAlignment = Alignment.Center,
                ) {
                    Text(
                        text = if (wave.isActive) {
                            "Следующие треки появятся здесь"
                        } else {
                            "Нажмите «Запустить волну», чтобы начать подбор"
                        },
                        style = MaterialTheme.typography.bodyMedium,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        textAlign = TextAlign.Center,
                    )
                }
            }
        }

        itemsIndexed(
            items = wave.upcoming,
            key = { _, item -> item.recommendationId },
        ) { _, item ->
            TrackRow(
                track = item.track,
                isCurrent = currentKey != null && item.track.playbackKey == currentKey,
                download = uiState.downloads.downloadFor(item.track),
                onDownloadClick = { viewModel.toggleTrackDownload(item.track) },
            )
        }

        if (wave.isLoading && isActiveWave) {
            item(key = "wave-loading-more") {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(vertical = 12.dp),
                    horizontalArrangement = Arrangement.Center,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    CircularProgressIndicator(
                        modifier = Modifier.size(18.dp),
                        strokeWidth = 2.dp,
                    )
                    Spacer(Modifier.size(8.dp))
                    Text(
                        text = "Добавляем новые рекомендации…",
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
            }
        }

        item(key = "wave-bottom-space") {
            Spacer(Modifier.height(16.dp))
        }
    }
}

private fun waveSubtitle(
    isActive: Boolean,
    current: RecommendationItem?,
    coldStart: Boolean,
): String = when {
    coldStart -> "Холодный старт"
    isActive && current != null -> sourceBucketLabel(current.sourceBucket)
    isActive -> "Волна играет"
    else -> "Ваша персональная волна"
}

private fun sourceBucketLabel(bucket: String): String = when (bucket) {
    "graph_discovery" -> "Похожие треки"
    "familiar" -> "Знакомые мотивы"
    "social" -> "Выбор слушателей"
    "exploration" -> "Новые открытия"
    "cold_start" -> "Старт подбора"
    else -> bucket.ifBlank { "Рекомендации" }
}
