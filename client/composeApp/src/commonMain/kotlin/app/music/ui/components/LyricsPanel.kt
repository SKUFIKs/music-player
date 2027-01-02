package app.music.ui.components

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material.icons.rounded.MusicNote
import androidx.compose.material.icons.rounded.Subtitles
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import app.music.lyrics.LrcParser
import app.music.ui.AppUiState
import app.music.ui.LocalAppStrings
import app.music.ui.LyricsContentMode
import app.music.ui.lyricsContentMode

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun LyricsPanel(
    uiState: AppUiState,
    onClose: () -> Unit,
    onRetry: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val strings = LocalAppStrings.current
    val state = uiState.lyrics
    val lines = state.parsedLines
    val activeIndex = LrcParser.activeLineIndex(lines, uiState.playback.positionMs)
    val listState = rememberLazyListState()

    LaunchedEffect(activeIndex) {
        if (activeIndex in lines.indices) {
            listState.animateScrollToItem(activeIndex)
        }
    }

    Surface(
        modifier = modifier.fillMaxSize(),
        color = MaterialTheme.colorScheme.background,
    ) {
        Scaffold(
            contentWindowInsets = WindowInsets.safeDrawing,
            topBar = {
                TopAppBar(
                    title = { Text(strings.lyrics.title) },
                    navigationIcon = {
                        IconButton(onClick = onClose) {
                            Icon(
                                imageVector = Icons.Rounded.Close,
                                contentDescription = strings.lyrics.close,
                            )
                        }
                    },
                )
            },
        ) { innerPadding ->
            when (lyricsContentMode(state)) {
                LyricsContentMode.LOADING -> LoadingPane(
                    message = strings.lyrics.loading,
                    modifier = Modifier.padding(innerPadding),
                )

                LyricsContentMode.UNAVAILABLE -> EmptyPane(
                    icon = Icons.Rounded.Subtitles,
                    title = strings.lyrics.unavailableTitle,
                    subtitle = state.error.orEmpty(),
                    modifier = Modifier.padding(innerPadding),
                )

                LyricsContentMode.ERROR -> ErrorPane(
                    message = state.error.orEmpty(),
                    onRetry = onRetry,
                    modifier = Modifier.padding(innerPadding),
                )

                LyricsContentMode.INSTRUMENTAL -> EmptyPane(
                    icon = Icons.Rounded.MusicNote,
                    title = strings.lyrics.instrumentalTitle,
                    subtitle = strings.lyrics.instrumentalSubtitle,
                    modifier = Modifier.padding(innerPadding),
                )

                LyricsContentMode.SYNCED -> LazyColumn(
                    state = listState,
                    modifier = Modifier
                        .fillMaxSize()
                        .padding(innerPadding),
                    contentPadding = PaddingValues(horizontal = 24.dp, vertical = 32.dp),
                ) {
                    itemsIndexed(
                        items = lines,
                        key = { index, line -> "${line.timeMs}:$index" },
                    ) { index, line ->
                        val isActive = index == activeIndex
                        Text(
                            text = line.text,
                            style = MaterialTheme.typography.titleMedium,
                            fontWeight = if (isActive) FontWeight.Bold else FontWeight.Normal,
                            color = if (isActive) {
                                MaterialTheme.colorScheme.primary
                            } else {
                                MaterialTheme.colorScheme.onSurfaceVariant
                            },
                            textAlign = TextAlign.Center,
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(vertical = 10.dp),
                        )
                    }
                }

                LyricsContentMode.PLAIN -> Column(
                    modifier = Modifier
                        .fillMaxSize()
                        .padding(innerPadding)
                        .verticalScroll(rememberScrollState())
                        .padding(horizontal = 24.dp, vertical = 28.dp),
                ) {
                    Text(
                        text = state.lyrics?.plainLyrics.orEmpty(),
                        style = MaterialTheme.typography.bodyLarge,
                        color = MaterialTheme.colorScheme.onSurface,
                        textAlign = TextAlign.Center,
                        modifier = Modifier.fillMaxWidth(),
                    )
                }

                LyricsContentMode.EMPTY -> EmptyPane(
                    icon = Icons.Rounded.Subtitles,
                    title = strings.lyrics.notFoundTitle,
                    subtitle = strings.lyrics.notFoundSubtitle,
                    modifier = Modifier.padding(innerPadding),
                )
            }
        }
    }
}
