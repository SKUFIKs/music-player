package app.music.ui.screens

import androidx.compose.foundation.clickable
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
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ArrowBack
import androidx.compose.material.icons.automirrored.rounded.PlaylistPlay
import androidx.compose.material.icons.rounded.Add
import androidx.compose.material.icons.rounded.PlayArrow
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.Shuffle
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LocalContentColor
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedCard
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import app.music.domain.Playlist
import app.music.domain.PlaylistTrack
import app.music.ui.AppUiState
import app.music.ui.AppStrings
import app.music.ui.AppViewModel
import app.music.ui.LocalAppStrings
import app.music.ui.PlatformBackHandler
import app.music.ui.components.EmptyPane
import app.music.ui.components.ErrorPane
import app.music.ui.components.InlineNoticeBanner
import app.music.ui.components.LoadingPane
import app.music.ui.components.TrackCover
import app.music.ui.components.TrackDownloadButton
import app.music.ui.formatDuration

@Composable
fun PlaylistsScreen(
    uiState: AppUiState,
    viewModel: AppViewModel,
) {
    val playlistsState = uiState.playlists
    if (playlistsState.detailPlaylistId != null) {
        PlaylistDetailContent(
            uiState = uiState,
            viewModel = viewModel,
        )
    } else {
        PlaylistListContent(
            uiState = uiState,
            viewModel = viewModel,
        )
    }

    if (playlistsState.createDialogOpen) {
        CreatePlaylistDialog(
            uiState = uiState,
            viewModel = viewModel,
        )
    }
}

@Composable
private fun PlaylistListContent(
    uiState: AppUiState,
    viewModel: AppViewModel,
) {
    val strings = LocalAppStrings.current
    val state = uiState.playlists
    Column(
        modifier = Modifier
            .fillMaxSize()
            .padding(horizontal = 16.dp),
    ) {
        Spacer(Modifier.height(10.dp))
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Text(
                text = strings.playlists.subtitle,
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.weight(1f),
            )
            IconButton(
                onClick = viewModel::refreshPlaylists,
                enabled = !state.isLoading,
            ) {
                Icon(
                    imageVector = Icons.Rounded.Refresh,
                    contentDescription = strings.playlists.refresh,
                )
            }
            Button(
                onClick = viewModel::openCreatePlaylist,
                enabled = !state.isLoading,
            ) {
                Icon(
                    imageVector = Icons.Rounded.Add,
                    contentDescription = null,
                    modifier = Modifier.size(18.dp),
                )
                Spacer(Modifier.width(6.dp))
                Text(strings.playlists.create)
            }
        }
        Spacer(Modifier.height(8.dp))

        when {
            state.items.isEmpty() && state.isLoading -> LoadingPane(strings.playlists.loading)
            state.items.isEmpty() && state.error != null -> ErrorPane(
                message = state.error,
                onRetry = viewModel::refreshPlaylists,
                retryEnabled = !state.isLoading,
                modifier = Modifier.padding(top = 36.dp),
            )

            state.items.isEmpty() -> EmptyPane(
                icon = Icons.AutoMirrored.Rounded.PlaylistPlay,
                title = strings.playlists.emptyTitle,
                subtitle = strings.playlists.emptySubtitle,
                modifier = Modifier.padding(top = 48.dp),
            )

            else -> LazyColumn(
                modifier = Modifier.fillMaxSize(),
                contentPadding = PaddingValues(top = 4.dp, bottom = 16.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                if (state.error != null) {
                    item(key = "playlists-error") {
                        InlineNoticeBanner(
                            message = state.error,
                            isError = true,
                            onRetry = viewModel::refreshPlaylists,
                            retryEnabled = !state.isLoading,
                        )
                    }
                }
                itemsIndexed(
                    items = state.items,
                    key = { _, playlist -> playlist.id },
                ) { _, playlist ->
                    PlaylistCard(
                        playlist = playlist,
                        isOwn = uiState.currentUser?.id == playlist.ownerId,
                        strings = strings,
                        onClick = { viewModel.openPlaylist(playlist.id) },
                    )
                }
            }
        }
    }
}

@Composable
private fun PlaylistCard(
    playlist: Playlist,
    isOwn: Boolean,
    strings: AppStrings,
    onClick: () -> Unit,
) {
    OutlinedCard(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(16.dp))
            .clickable(
                onClickLabel = strings.playlists.openLabel(playlist.title),
                onClick = onClick,
            ),
    ) {
        Column(
            modifier = Modifier.padding(horizontal = 16.dp, vertical = 14.dp),
            verticalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Text(
                    text = playlist.title.ifBlank { strings.common.unnamedTrack },
                    style = MaterialTheme.typography.titleMedium,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                if (playlist.isCollaborative) {
                    Surface(
                        shape = RoundedCornerShape(12.dp),
                        color = MaterialTheme.colorScheme.secondaryContainer,
                        contentColor = MaterialTheme.colorScheme.onSecondaryContainer,
                    ) {
                        Text(
                            text = strings.playlists.collaborative,
                            style = MaterialTheme.typography.labelSmall,
                            modifier = Modifier.padding(horizontal = 8.dp, vertical = 4.dp),
                        )
                    }
                }
            }
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Text(
                    text = when {
                        isOwn && playlist.ownerUsername.isBlank() -> strings.playlists.yourPlaylist
                        isOwn -> strings.playlists.yourPlaylistWithOwner(playlist.ownerUsername)
                        playlist.ownerUsername.isNotBlank() -> playlist.ownerUsername
                        else -> strings.playlists.playlistLabel
                    },
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                Text(
                    text = strings.playlists.tracksCount(playlist.trackCount),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }
    }
}

@Composable
private fun PlaylistDetailContent(
    uiState: AppUiState,
    viewModel: AppViewModel,
) {
    val strings = LocalAppStrings.current
    val state = uiState.playlists
    val playlist = state.selectedPlaylist

    PlatformBackHandler(enabled = true) {
        viewModel.closePlaylist()
    }

    Column(
        modifier = Modifier
            .fillMaxSize()
            .padding(horizontal = 16.dp),
    ) {
        Spacer(Modifier.height(8.dp))
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            IconButton(onClick = viewModel::closePlaylist) {
                Icon(
                    imageVector = Icons.AutoMirrored.Rounded.ArrowBack,
                    contentDescription = strings.playlists.backToPlaylists,
                )
            }
            Column(modifier = Modifier.weight(1f)) {
                Text(
                    text = playlist?.title?.ifBlank { strings.common.unnamedTrack }
                        ?: strings.playlists.playlistLabel,
                    style = MaterialTheme.typography.titleLarge,
                    fontWeight = FontWeight.Bold,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                )
                if (playlist != null) {
                    val owner = when {
                        uiState.currentUser?.id == playlist.ownerId -> strings.playlists.yourPlaylist
                        playlist.ownerUsername.isNotBlank() -> playlist.ownerUsername
                        else -> strings.playlists.playlistLabel
                    }
                    Text(
                        text = buildString {
                            append(owner)
                            if (playlist.isCollaborative) {
                                append(" · ${strings.playlists.collaborative}")
                            }
                            append(" · ${strings.playlists.tracksCount(playlist.trackCount)}")
                        },
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
            }
        }
        Spacer(Modifier.height(8.dp))

        when {
            state.isDetailLoading && playlist == null -> LoadingPane(strings.playlists.loadingDetail)
            state.detailError != null && playlist == null -> ErrorPane(
                message = state.detailError,
                onRetry = viewModel::retryPlaylist,
                retryEnabled = !state.isDetailLoading,
                modifier = Modifier.padding(top = 32.dp),
            )

            playlist == null -> ErrorPane(
                message = strings.playlists.notFound,
                onRetry = viewModel::retryPlaylist,
                modifier = Modifier.padding(top = 32.dp),
            )

            else -> {
                if (state.detailError != null) {
                    InlineNoticeBanner(
                        message = state.detailError,
                        isError = true,
                        onRetry = viewModel::retryPlaylist,
                        retryEnabled = !state.isDetailLoading,
                        modifier = Modifier.padding(bottom = 8.dp),
                    )
                }
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Button(
                        onClick = viewModel::playSelectedPlaylist,
                        enabled = playlist.tracks.isNotEmpty(),
                        modifier = Modifier
                            .weight(1f)
                            .height(52.dp),
                        shape = RoundedCornerShape(16.dp),
                    ) {
                        Icon(
                            imageVector = Icons.Rounded.PlayArrow,
                            contentDescription = null,
                            modifier = Modifier.size(22.dp),
                        )
                        Spacer(Modifier.width(8.dp))
                        Text(strings.playlists.playAll)
                    }
                    OutlinedButton(
                        onClick = viewModel::playSelectedPlaylistShuffled,
                        enabled = playlist.tracks.isNotEmpty(),
                        modifier = Modifier
                            .weight(1f)
                            .height(52.dp),
                        shape = RoundedCornerShape(16.dp),
                    ) {
                        Icon(
                            imageVector = Icons.Rounded.Shuffle,
                            contentDescription = null,
                            modifier = Modifier.size(20.dp),
                        )
                        Spacer(Modifier.width(6.dp))
                        Text(strings.playlists.shuffle)
                    }
                }
                Spacer(Modifier.height(8.dp))
                val orderedTracks = playlist.tracks.sortedBy { it.position }
                if (orderedTracks.isEmpty()) {
                    Box(
                        modifier = Modifier
                            .fillMaxWidth()
                            .weight(1f),
                        contentAlignment = Alignment.TopCenter,
                    ) {
                        EmptyPane(
                            icon = Icons.AutoMirrored.Rounded.PlaylistPlay,
                            title = strings.playlists.emptyDetailTitle,
                            subtitle = strings.playlists.emptyDetailSubtitle,
                            modifier = Modifier.padding(top = 32.dp),
                        )
                    }
                } else {
                    LazyColumn(
                        modifier = Modifier.weight(1f),
                        contentPadding = PaddingValues(top = 4.dp, bottom = 16.dp),
                        verticalArrangement = Arrangement.spacedBy(4.dp),
                    ) {
                        itemsIndexed(
                            items = orderedTracks,
                            key = { index, item ->
                                "${item.track.id ?: item.track.playbackKey}:${item.position}:$index"
                            },
                        ) { _, item ->
                            PlaylistTrackRow(
                                item = item,
                                strings = strings,
                                download = uiState.downloads.downloadFor(item.track),
                                onDownloadClick = {
                                    viewModel.toggleTrackDownload(item.track)
                                },
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun PlaylistTrackRow(
    item: PlaylistTrack,
    strings: AppStrings,
    download: app.music.domain.TrackDownload?,
    onDownloadClick: () -> Unit,
) {
    val track = item.track
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .padding(vertical = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(
            text = item.position.toString(),
            style = MaterialTheme.typography.labelLarge,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            textAlign = TextAlign.Center,
            modifier = Modifier.width(28.dp),
        )
        TrackCover(
            track = track,
            modifier = Modifier.size(52.dp),
            cornerRadius = 10.dp,
        )
        Spacer(Modifier.width(12.dp))
        Column(modifier = Modifier.weight(1f)) {
            Text(
                text = track.title.ifBlank { strings.common.unnamedTrack },
                style = MaterialTheme.typography.titleMedium,
                fontWeight = FontWeight.Medium,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            Text(
                text = track.artist.ifBlank { strings.common.unknownArtist },
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
        Spacer(Modifier.width(8.dp))
        Text(
            text = formatDuration(track.durationSec),
            style = MaterialTheme.typography.labelMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        TrackDownloadButton(
            download = download,
            onClick = onDownloadClick,
        )
    }
}

@Composable
private fun CreatePlaylistDialog(
    uiState: AppUiState,
    viewModel: AppViewModel,
) {
    val strings = LocalAppStrings.current
    val state = uiState.playlists
    AlertDialog(
        onDismissRequest = viewModel::closeCreatePlaylist,
        title = { Text(strings.playlists.dialogTitle) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                OutlinedTextField(
                    value = state.createTitle,
                    onValueChange = viewModel::onCreatePlaylistTitleChange,
                    modifier = Modifier.fillMaxWidth(),
                    enabled = !state.isCreating,
                    singleLine = true,
                    label = { Text(strings.playlists.nameLabel) },
                    isError = state.createError != null,
                )
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    Column(modifier = Modifier.weight(1f)) {
                        Text(
                            text = strings.playlists.collaborativeTitle,
                            style = MaterialTheme.typography.bodyLarge,
                        )
                        Text(
                            text = strings.playlists.collaborativeHint,
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                    Switch(
                        checked = state.createCollaborative,
                        onCheckedChange = viewModel::onCreatePlaylistCollaborativeChange,
                        enabled = !state.isCreating,
                    )
                }
                state.createError?.let { error ->
                    Text(
                        text = error,
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.error,
                    )
                }
            }
        },
        confirmButton = {
            Button(
                onClick = viewModel::submitCreatePlaylist,
                enabled = !state.isCreating && state.createTitle.isNotBlank(),
            ) {
                if (state.isCreating) {
                    CircularProgressIndicator(
                        modifier = Modifier.size(18.dp),
                        strokeWidth = 2.dp,
                        color = LocalContentColor.current,
                    )
                } else {
                    Text(strings.common.create)
                }
            }
        },
        dismissButton = {
            TextButton(
                onClick = viewModel::closeCreatePlaylist,
                enabled = !state.isCreating,
            ) {
                Text(strings.common.cancel)
            }
        },
    )
}
