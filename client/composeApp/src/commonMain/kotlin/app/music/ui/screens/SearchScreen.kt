package app.music.ui.screens

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Search
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.LocalContentColor
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.unit.dp
import app.music.ui.AppUiState
import app.music.ui.AppViewModel
import app.music.ui.LocalAppStrings
import app.music.ui.components.EmptyPane
import app.music.ui.components.ErrorPane
import app.music.ui.components.LoadingPane
import app.music.ui.components.TrackRow

@Composable
fun SearchScreen(
    uiState: AppUiState,
    viewModel: AppViewModel,
) {
    val strings = LocalAppStrings.current
    val search = uiState.search
    val currentKey = uiState.playback.currentTrack?.playbackKey
    val focusManager = LocalFocusManager.current
    val submit = {
        focusManager.clearFocus()
        viewModel.submitSearch()
    }

    Column(
        modifier = Modifier
            .fillMaxSize()
            .padding(horizontal = 16.dp),
    ) {
        Spacer(Modifier.height(8.dp))
        Text(
            text = strings.search.title,
            style = MaterialTheme.typography.headlineSmall,
            fontWeight = FontWeight.Bold,
        )
        Text(
            text = strings.search.subtitle,
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        Spacer(Modifier.height(12.dp))
        Row(
            modifier = Modifier,
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            OutlinedTextField(
                value = search.query,
                onValueChange = viewModel::onSearchQueryChange,
                modifier = Modifier.weight(1f),
                enabled = !search.isLoading,
                singleLine = true,
                placeholder = { Text(strings.search.placeholder) },
                leadingIcon = {
                    Icon(
                        imageVector = Icons.Rounded.Search,
                        contentDescription = null,
                    )
                },
                shape = RoundedCornerShape(28.dp),
                keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search),
                keyboardActions = KeyboardActions(onSearch = { submit() }),
            )
            Button(
                onClick = submit,
                enabled = !search.isLoading,
                modifier = Modifier.height(56.dp),
                contentPadding = PaddingValues(horizontal = 16.dp),
            ) {
                if (search.isLoading) {
                    CircularProgressIndicator(
                        modifier = Modifier.size(18.dp),
                        strokeWidth = 2.dp,
                        color = LocalContentColor.current,
                    )
                } else {
                    Text(strings.search.find)
                }
            }
        }
        Spacer(Modifier.height(8.dp))
        Box(modifier = Modifier.fillMaxSize()) {
            when {
                search.isLoading -> LoadingPane(strings.search.searching)
                search.error != null -> ErrorPane(
                    message = search.error,
                    onRetry = if (search.query.isBlank()) null else viewModel::submitSearch,
                )
                !search.hasSearched -> EmptyPane(
                    icon = Icons.Rounded.Search,
                    title = strings.search.emptyTitle,
                    subtitle = strings.search.emptySubtitle,
                )
                search.results.isEmpty() -> EmptyPane(
                    icon = Icons.Rounded.Search,
                    title = strings.search.noResultsTitle,
                    subtitle = strings.search.noResultsSubtitle,
                )
                else -> LazyColumn(
                    modifier = Modifier.fillMaxSize(),
                    contentPadding = PaddingValues(top = 4.dp, bottom = 16.dp),
                    verticalArrangement = Arrangement.spacedBy(2.dp),
                ) {
                    itemsIndexed(
                        items = search.results,
                        key = { index, track -> "${track.playbackKey}:$index" },
                    ) { _, track ->
                        TrackRow(
                            track = track,
                            onClick = { viewModel.playTrack(track, search.results) },
                            isCurrent = currentKey != null && track.playbackKey == currentKey,
                            onAddToPlaylist = { viewModel.openAddToPlaylist(track) },
                            isLiked = uiState.isTrackLiked(track),
                            likePending = uiState.isTrackLikePending(track),
                            onToggleLike = { viewModel.toggleSearchTrackLike(track) },
                        )
                    }
                }
            }
        }
    }
}
