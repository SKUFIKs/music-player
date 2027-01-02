package app.music.ui.screens

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ArrowBack
import androidx.compose.material.icons.rounded.ErrorOutline
import androidx.compose.material.icons.rounded.MusicNote
import androidx.compose.material.icons.rounded.Pause
import androidx.compose.material.icons.rounded.PlayArrow
import androidx.compose.material.icons.rounded.SkipNext
import androidx.compose.material.icons.rounded.SkipPrevious
import androidx.compose.material.icons.rounded.Subtitles
import androidx.compose.material.icons.rounded.ThumbDown
import androidx.compose.material.icons.rounded.ThumbUp
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilledIconButton
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LocalContentColor
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Slider
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import app.music.domain.PlaybackStatus
import app.music.ui.AppUiState
import app.music.ui.AppViewModel
import app.music.ui.LocalAppStrings
import app.music.ui.PlatformBackHandler
import app.music.ui.clampSeekPosition
import app.music.ui.components.EmptyPane
import app.music.ui.components.LyricsPanel
import app.music.ui.components.TrackCover
import app.music.ui.components.TrackDownloadButton
import app.music.ui.formatTimeMs
import kotlin.math.roundToLong

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun PlayerScreen(
    uiState: AppUiState,
    viewModel: AppViewModel,
) {
    val strings = LocalAppStrings.current
    val playback = uiState.playback
    val track = playback.currentTrack

    PlatformBackHandler(enabled = true) {
        if (uiState.lyrics.isOpen) {
            viewModel.closeLyrics()
        } else {
            viewModel.closePlayer()
        }
    }

    Box(modifier = Modifier.fillMaxSize()) {
        Scaffold(
        modifier = Modifier.fillMaxSize(),
        contentWindowInsets = WindowInsets.safeDrawing,
        topBar = {
            TopAppBar(
                title = {
                    Text(
                        text = strings.player.nowPlaying,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                },
                navigationIcon = {
                    IconButton(onClick = viewModel::closePlayer) {
                        Icon(
                            imageVector = Icons.AutoMirrored.Rounded.ArrowBack,
                            contentDescription = strings.common.back,
                        )
                    }
                },
                actions = {
                    track?.let { currentTrack ->
                        if (uiState.canDownloadTrack(currentTrack)) {
                            TrackDownloadButton(
                                download = uiState.downloads.downloadFor(currentTrack),
                                onClick = { viewModel.toggleTrackDownload(currentTrack) },
                            )
                        }
                    }
                },
            )
        },
    ) { innerPadding ->
        if (track == null) {
            Box(
                modifier = Modifier
                    .fillMaxSize()
                    .padding(innerPadding),
                contentAlignment = Alignment.Center,
            ) {
                EmptyPane(
                    icon = Icons.Rounded.MusicNote,
                    title = strings.player.nothingTitle,
                    subtitle = strings.player.nothingSubtitle,
                )
            }
            return@Scaffold
        }

        val durationMs = playback.durationMs.coerceAtLeast(0L)
        var isDragging by remember(track.playbackKey) { mutableStateOf(false) }
        var draggedPositionMs by remember(track.playbackKey) { mutableLongStateOf(0L) }
        val sliderMax = if (durationMs > 0L) durationMs.toFloat() else 1f
        val shownPositionMs = if (isDragging) {
            clampSeekPosition(draggedPositionMs, durationMs)
        } else {
            clampSeekPosition(playback.positionMs, durationMs)
        }
        val sliderValue = (shownPositionMs.toFloat() / sliderMax).coerceIn(0f, 1f) * sliderMax

        Column(
            modifier = Modifier
                .fillMaxSize()
                .padding(innerPadding)
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 24.dp)
                .padding(bottom = 28.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            Spacer(Modifier.height(8.dp))
            TrackCover(
                track = track,
                modifier = Modifier
                    .widthIn(max = 320.dp)
                    .fillMaxWidth()
                    .aspectRatio(1f),
                cornerRadius = 24.dp,
                contentDescription = strings.player.coverDescription(track.title),
            )
            Spacer(Modifier.height(20.dp))
            Text(
                text = track.title.ifBlank { strings.common.unnamedTrack },
                style = MaterialTheme.typography.headlineSmall,
                fontWeight = FontWeight.Bold,
                textAlign = TextAlign.Center,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
            Spacer(Modifier.height(4.dp))
            Text(
                text = track.artist.ifBlank { strings.common.unknownArtist },
                style = MaterialTheme.typography.titleMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                textAlign = TextAlign.Center,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            if (track.album.isNotBlank()) {
                Spacer(Modifier.height(2.dp))
                Text(
                    text = track.album,
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.85f),
                    textAlign = TextAlign.Center,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }

            Spacer(Modifier.height(12.dp))
            when (playback.status) {
                PlaybackStatus.LOADING -> {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        CircularProgressIndicator(
                            modifier = Modifier.size(16.dp),
                            strokeWidth = 2.dp,
                        )
                        Text(
                            text = strings.player.loadingStream,
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                }
                PlaybackStatus.ERROR -> {
                    Surface(
                        modifier = Modifier.fillMaxWidth(),
                        color = MaterialTheme.colorScheme.errorContainer,
                        contentColor = MaterialTheme.colorScheme.onErrorContainer,
                        shape = RoundedCornerShape(14.dp),
                    ) {
                        Row(
                            modifier = Modifier.padding(12.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Icon(
                                imageVector = Icons.Rounded.ErrorOutline,
                                contentDescription = null,
                                modifier = Modifier.size(20.dp),
                            )
                            Spacer(Modifier.size(8.dp))
                            Text(
                                text = playback.errorMessage?.takeIf { it.isNotBlank() }
                                    ?: strings.player.playbackFailed,
                                style = MaterialTheme.typography.bodyMedium,
                            )
                        }
                    }
                }
                PlaybackStatus.ENDED -> {
                    Text(
                        text = strings.player.ended,
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        textAlign = TextAlign.Center,
                    )
                }
                else -> {
                    Spacer(Modifier.height(16.dp))
                }
            }

            Spacer(Modifier.height(8.dp))
            Slider(
                value = sliderValue,
                onValueChange = { rawValue ->
                    if (durationMs > 0L) {
                        isDragging = true
                        draggedPositionMs = rawValue.roundToLong().coerceIn(0L, durationMs)
                    }
                },
                modifier = Modifier.fillMaxWidth(),
                enabled = durationMs > 0L,
                valueRange = 0f..sliderMax,
                onValueChangeFinished = {
                    if (isDragging) {
                        val target = clampSeekPosition(draggedPositionMs, durationMs)
                        isDragging = false
                        viewModel.seekTo(target)
                    }
                },
            )
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Text(
                    text = formatTimeMs(if (isDragging) draggedPositionMs else playback.positionMs),
                    style = MaterialTheme.typography.labelMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                Text(
                    text = formatTimeMs(durationMs),
                    style = MaterialTheme.typography.labelMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }

            Spacer(Modifier.height(8.dp))
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceEvenly,
            ) {
                IconButton(
                    onClick = viewModel::previous,
                    enabled = playback.hasPrevious,
                    modifier = Modifier.size(56.dp),
                ) {
                    Icon(
                        imageVector = Icons.Rounded.SkipPrevious,
                        contentDescription = strings.common.previousTrack,
                        modifier = Modifier.size(36.dp),
                    )
                }
                FilledIconButton(
                    onClick = viewModel::togglePlayPause,
                    modifier = Modifier.size(72.dp),
                ) {
                    if (playback.status == PlaybackStatus.LOADING) {
                        CircularProgressIndicator(
                            modifier = Modifier.size(28.dp),
                            strokeWidth = 3.dp,
                            color = LocalContentColor.current,
                        )
                    } else {
                        Icon(
                            imageVector = if (playback.isPlaying) {
                                Icons.Rounded.Pause
                            } else {
                                Icons.Rounded.PlayArrow
                            },
                            contentDescription = if (playback.isPlaying) {
                                strings.common.pause
                            } else {
                                strings.common.play
                            },
                            modifier = Modifier.size(40.dp),
                        )
                    }
                }
                IconButton(
                    onClick = viewModel::next,
                    enabled = playback.hasNext,
                    modifier = Modifier.size(56.dp),
                ) {
                    Icon(
                        imageVector = Icons.Rounded.SkipNext,
                        contentDescription = strings.common.nextTrack,
                        modifier = Modifier.size(36.dp),
                    )
                }
            }

            Spacer(Modifier.height(20.dp))
            val trackId = track.id?.takeIf { it.isNotBlank() }
            val currentReaction = uiState.reactionFor(trackId)
            val isPending = uiState.isReactionPending(trackId)
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                ReactionButton(
                    selected = currentReaction == 1,
                    enabled = trackId != null && !isPending,
                    loading = isPending,
                    icon = Icons.Rounded.ThumbUp,
                    label = strings.player.like,
                    onClick = { viewModel.onLike(track) },
                    modifier = Modifier.weight(1f),
                )
                ReactionButton(
                    selected = currentReaction == -1,
                    enabled = trackId != null && !isPending,
                    loading = isPending,
                    icon = Icons.Rounded.ThumbDown,
                    label = strings.player.dislike,
                    onClick = { viewModel.onDislike(track) },
                    modifier = Modifier.weight(1f),
                )
            }
            Spacer(Modifier.height(8.dp))
            OutlinedButton(
                onClick = { viewModel.onBanTrack(track) },
                enabled = track.id?.isNotBlank() == true || track.title.isNotBlank(),
                modifier = Modifier
                    .fillMaxWidth()
                    .height(44.dp),
                shape = RoundedCornerShape(22.dp),
            ) {
                Text(strings.player.banTrack)
            }
            if (trackId == null) {
                Spacer(Modifier.height(8.dp))
                Text(
                    text = strings.player.reactionSyncHint,
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    textAlign = TextAlign.Center,
                )
            }
            Spacer(Modifier.height(12.dp))
            OutlinedButton(
                onClick = viewModel::openLyrics,
                modifier = Modifier
                    .fillMaxWidth()
                    .height(48.dp),
                shape = RoundedCornerShape(24.dp),
            ) {
                Icon(
                    imageVector = Icons.Rounded.Subtitles,
                    contentDescription = null,
                    modifier = Modifier.size(20.dp),
                )
                Spacer(Modifier.size(8.dp))
                Text(strings.player.lyricsButton)
            }
            Spacer(Modifier.height(12.dp))
        }
    }

        if (uiState.lyrics.isOpen) {
            LyricsPanel(
                uiState = uiState,
                onClose = viewModel::closeLyrics,
                onRetry = viewModel::retryLyrics,
            )
        }
    }
}

@Composable
private fun ReactionButton(
    selected: Boolean,
    enabled: Boolean,
    loading: Boolean,
    icon: ImageVector,
    label: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = MaterialTheme.colorScheme
    val containerColor = if (selected) colors.primary else colors.surfaceVariant
    val contentColor = if (selected) colors.onPrimary else colors.onSurfaceVariant
    Button(
        onClick = onClick,
        enabled = enabled,
        modifier = modifier.height(48.dp),
        shape = RoundedCornerShape(24.dp),
        contentPadding = PaddingValues(horizontal = 12.dp),
        colors = ButtonDefaults.buttonColors(
            containerColor = containerColor,
            contentColor = contentColor,
            disabledContainerColor = containerColor.copy(alpha = if (selected) 0.65f else 0.5f),
            disabledContentColor = contentColor.copy(alpha = 0.85f),
        ),
    ) {
        if (loading) {
            CircularProgressIndicator(
                modifier = Modifier.size(18.dp),
                strokeWidth = 2.dp,
                color = LocalContentColor.current,
            )
        } else {
            Icon(
                imageVector = icon,
                contentDescription = null,
                modifier = Modifier.size(20.dp),
            )
        }
        Spacer(Modifier.size(8.dp))
        Text(
            text = label,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}
