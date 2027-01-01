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
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.DownloadForOffline
import androidx.compose.material.icons.rounded.FavoriteBorder
import androidx.compose.material.icons.rounded.OfflinePin
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import app.music.domain.LikedSongsDownloadState
import app.music.ui.AppUiState
import app.music.ui.AppViewModel
import app.music.ui.components.EmptyPane
import app.music.ui.components.ErrorPane
import app.music.ui.components.InlineNoticeBanner
import app.music.ui.components.LoadingPane
import app.music.ui.components.TrackRow

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun FavoritesScreen(
    uiState: AppUiState,
    viewModel: AppViewModel,
    showTitle: Boolean = true,
) {
    val favorites = uiState.favorites
    val likedDownload = uiState.downloads.likedSongs
    val currentKey = uiState.playback.currentTrack?.playbackKey

    Column(
        modifier = Modifier
            .fillMaxSize()
            .padding(horizontal = 16.dp),
    ) {
        Spacer(Modifier.height(8.dp))
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Column(modifier = Modifier.weight(1f)) {
                if (showTitle) {
                    Text(
                        text = "Избранное",
                        style = MaterialTheme.typography.headlineSmall,
                        fontWeight = FontWeight.Bold,
                    )
                }
                Text(
                    text = "Треков: ${favorites.total.coerceAtLeast(favorites.items.size)}",
                    style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                if (likedDownload.enabled) {
                    Text(
                        text = likedDownloadStatusText(likedDownload),
                        style = MaterialTheme.typography.bodySmall,
                        color = when {
                            likedDownload.errorMessage != null || likedDownload.failed > 0 ->
                                MaterialTheme.colorScheme.error

                            likedDownload.isFullyDownloaded -> MaterialTheme.colorScheme.primary
                            else -> MaterialTheme.colorScheme.onSurfaceVariant
                        },
                    )
                }
            }
            IconButton(
                onClick = viewModel::toggleLikedSongsDownload,
                enabled = favorites.items.isNotEmpty() || likedDownload.enabled,
            ) {
                LikedSongsDownloadIcon(likedDownload)
            }
            IconButton(
                onClick = viewModel::refreshFavorites,
                enabled = !favorites.isLoading && !favorites.isRefreshing,
            ) {
                Icon(
                    imageVector = Icons.Rounded.Refresh,
                    contentDescription = "Обновить избранное",
                )
            }
        }
        Spacer(Modifier.height(8.dp))
        PullToRefreshBox(
            isRefreshing = favorites.isRefreshing,
            onRefresh = viewModel::refreshFavorites,
            modifier = Modifier.fillMaxSize(),
        ) {
            when {
                favorites.items.isEmpty() && (favorites.isLoading || favorites.isRefreshing) -> {
                    LoadingPane("Загружаем избранное…")
                }
                favorites.items.isEmpty() && favorites.error != null -> {
                    Box(
                        modifier = Modifier
                            .fillMaxSize()
                            .verticalScroll(rememberScrollState()),
                    ) {
                        ErrorPane(
                            message = favorites.error,
                            onRetry = viewModel::refreshFavorites,
                            retryEnabled = !favorites.isRefreshing,
                        )
                    }
                }
                favorites.items.isEmpty() -> {
                    Box(
                        modifier = Modifier
                            .fillMaxSize()
                            .verticalScroll(rememberScrollState()),
                    ) {
                        EmptyPane(
                            icon = Icons.Rounded.FavoriteBorder,
                            title = "Пока пусто",
                            subtitle = "Поставьте лайк в плеере — трек появится здесь",
                            modifier = Modifier.padding(top = 56.dp),
                        )
                    }
                }
                else -> {
                    LazyColumn(
                        modifier = Modifier.fillMaxSize(),
                        contentPadding = PaddingValues(top = 4.dp, bottom = 16.dp),
                        verticalArrangement = Arrangement.spacedBy(2.dp),
                    ) {
                        val downloadError = likedDownload.errorMessage
                        if (downloadError != null || likedDownload.failed > 0) {
                            item(key = "liked-download-error") {
                                InlineNoticeBanner(
                                    message = downloadError
                                        ?: "Не удалось скачать любимые треки: ${likedDownload.failed}",
                                    isError = true,
                                    onRetry = viewModel::retryLikedSongsDownload,
                                    retryEnabled = !likedDownload.isSyncing,
                                    modifier = Modifier.padding(vertical = 6.dp),
                                )
                            }
                        }
                        if (favorites.error != null) {
                            item(key = "favorites-error") {
                                InlineNoticeBanner(
                                    message = favorites.error,
                                    isError = true,
                                    onRetry = viewModel::refreshFavorites,
                                    retryEnabled = !favorites.isRefreshing,
                                    modifier = Modifier.padding(vertical = 6.dp),
                                )
                            }
                        }
                        itemsIndexed(
                            items = favorites.items,
                            key = { index, track -> "${track.id ?: track.playbackKey}:$index" },
                        ) { _, track ->
                            TrackRow(
                                track = track,
                                onClick = { viewModel.playTrack(track, favorites.items) },
                                isCurrent = currentKey != null && track.playbackKey == currentKey,
                                showAlbum = true,
                                download = uiState.downloads.downloadFor(track),
                                onDownloadClick = { viewModel.toggleTrackDownload(track) },
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun LikedSongsDownloadIcon(state: LikedSongsDownloadState) {
    val busy = state.enabled && (state.isSyncing || state.pending > 0)
    when {
        busy -> {
            val total = state.total
            if (total > 0) {
                CircularProgressIndicator(
                    progress = {
                        (state.downloaded.toFloat() / total.toFloat()).coerceIn(0f, 1f)
                    },
                    modifier = Modifier.size(24.dp),
                    strokeWidth = 2.5.dp,
                )
            } else {
                CircularProgressIndicator(
                    modifier = Modifier.size(22.dp),
                    strokeWidth = 2.5.dp,
                )
            }
        }

        state.isFullyDownloaded -> {
            Icon(
                imageVector = Icons.Rounded.OfflinePin,
                contentDescription = "Скачано. Отключить скачивание любимых треков",
                tint = MaterialTheme.colorScheme.primary,
            )
        }

        state.enabled -> {
            Icon(
                imageVector = Icons.Rounded.DownloadForOffline,
                contentDescription = if (state.errorMessage != null || state.failed > 0) {
                    "Скачивание любимых треков с ошибками. Отключить"
                } else {
                    "Отключить скачивание любимых треков"
                },
                tint = if (state.errorMessage != null || state.failed > 0) {
                    MaterialTheme.colorScheme.error
                } else {
                    MaterialTheme.colorScheme.primary
                },
            )
        }

        else -> {
            Icon(
                imageVector = Icons.Rounded.DownloadForOffline,
                contentDescription = "Скачать любимые треки",
                tint = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}

private fun likedDownloadStatusText(state: LikedSongsDownloadState): String = when {
    state.total == 0 && state.isSyncing -> "Готовим скачивание любимых треков…"
    state.total == 0 && state.errorMessage != null -> "Не удалось обновить список для скачивания"
    state.total == 0 -> "Скачивание любимых треков включено"
    state.isSyncing || state.pending > 0 ->
        "Скачано ${state.downloaded} из ${state.total} · загружается…"

    state.failed > 0 -> "Скачано ${state.downloaded} из ${state.total} · ошибок: ${state.failed}"
    state.isFullyDownloaded -> "Скачано ${state.downloaded} из ${state.total} · доступно офлайн"
    else -> "Скачано ${state.downloaded} из ${state.total}"
}
