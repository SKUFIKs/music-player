package app.music.ui.components

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.PlaylistAdd
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import app.music.domain.Playlist
import app.music.ui.AddToPlaylistUiState
import app.music.ui.AppViewModel
import app.music.ui.LocalAppStrings

@Composable
fun AddToPlaylistDialog(
    state: AddToPlaylistUiState,
    viewModel: AppViewModel,
) {
    if (!state.isOpen) return
    val track = state.track ?: return
    val strings = LocalAppStrings.current
    AlertDialog(
        onDismissRequest = viewModel::dismissAddToPlaylist,
        title = { Text(strings.playlists.addDialogTitle) },
        text = {
            Column(
                modifier = Modifier.fillMaxWidth(),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                Text(
                    text = "${track.title.ifBlank { strings.common.unnamedTrack }} — " +
                        track.artist.ifBlank { strings.common.unknownArtist },
                    style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                when {
                    state.isLoading -> {
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(vertical = 20.dp),
                            horizontalArrangement = Arrangement.Center,
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            CircularProgressIndicator(
                                modifier = Modifier.size(22.dp),
                                strokeWidth = 2.dp,
                            )
                            Spacer(Modifier.width(10.dp))
                            Text(strings.playlists.addDialogLoading)
                        }
                    }

                    state.error != null && state.playlists.isEmpty() -> {
                        InlineNoticeBanner(
                            message = state.error,
                            isError = true,
                        )
                    }

                    state.playlists.isEmpty() -> {
                        Text(
                            text = strings.playlists.addDialogEmpty,
                            style = MaterialTheme.typography.bodyMedium,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }

                    else -> {
                        if (state.error != null) {
                            InlineNoticeBanner(
                                message = state.error,
                                isError = true,
                            )
                        }
                        LazyColumn(
                            modifier = Modifier
                                .fillMaxWidth()
                                .heightIn(max = 300.dp),
                            verticalArrangement = Arrangement.spacedBy(4.dp),
                        ) {
                            items(
                                items = state.playlists,
                                key = { it.id },
                            ) { playlist ->
                                PlaylistChoiceRow(
                                    playlist = playlist,
                                    isAdding = state.addingPlaylistId == playlist.id,
                                    enabled = state.addingPlaylistId == null,
                                    onClick = { viewModel.addTrackToPlaylist(playlist) },
                                )
                            }
                        }
                    }
                }
            }
        },
        confirmButton = {
            TextButton(
                onClick = viewModel::dismissAddToPlaylist,
                enabled = state.addingPlaylistId == null,
            ) {
                Text(strings.playlists.addDialogClose)
            }
        },
    )
}

@Composable
private fun PlaylistChoiceRow(
    playlist: Playlist,
    isAdding: Boolean,
    enabled: Boolean,
    onClick: () -> Unit,
) {
    val strings = LocalAppStrings.current
    Surface(
        modifier = Modifier
            .fillMaxWidth()
            .clickable(enabled = enabled, onClick = onClick),
        shape = RoundedCornerShape(12.dp),
        color = MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.55f),
    ) {
        Row(
            modifier = Modifier.padding(horizontal = 12.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            if (isAdding) {
                CircularProgressIndicator(
                    modifier = Modifier.size(20.dp),
                    strokeWidth = 2.dp,
                )
            } else {
                Icon(
                    imageVector = Icons.AutoMirrored.Rounded.PlaylistAdd,
                    contentDescription = null,
                    modifier = Modifier.size(20.dp),
                    tint = MaterialTheme.colorScheme.primary,
                )
            }
            Column(modifier = Modifier.weight(1f)) {
                Text(
                    text = playlist.title.ifBlank { strings.common.unnamedTrack },
                    style = MaterialTheme.typography.bodyLarge,
                    maxLines = 2,
                )
                Text(
                    text = strings.playlists.addDialogMeta(
                        playlist.isCollaborative,
                        playlist.trackCount,
                    ),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }
    }
}
