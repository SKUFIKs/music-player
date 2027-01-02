package app.music.ui.screens

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Tab
import androidx.compose.material3.TabRow
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import app.music.ui.AppUiState
import app.music.ui.AppViewModel
import app.music.ui.LibraryTab
import app.music.ui.LocalAppStrings

@Composable
fun MediaLibraryScreen(
    uiState: AppUiState,
    viewModel: AppViewModel,
) {
    val strings = LocalAppStrings.current
    Column(modifier = Modifier.fillMaxSize()) {
        Text(
            text = strings.library.title,
            style = MaterialTheme.typography.headlineSmall,
            fontWeight = FontWeight.Bold,
            modifier = Modifier.padding(start = 16.dp, end = 16.dp, top = 8.dp),
        )
        TabRow(
            selectedTabIndex = uiState.libraryTab.ordinal,
            modifier = Modifier.padding(top = 4.dp),
        ) {
            LibraryTab.entries.forEach { tab ->
                Tab(
                    selected = uiState.libraryTab == tab,
                    onClick = { viewModel.selectLibraryTab(tab) },
                    text = {
                        Text(
                            text = when (tab) {
                                LibraryTab.FAVORITES -> strings.library.favoritesTab
                                LibraryTab.PLAYLISTS -> strings.library.playlistsTab
                            },
                        )
                    },
                )
            }
        }
        when (uiState.libraryTab) {
            LibraryTab.FAVORITES -> FavoritesScreen(
                uiState = uiState,
                viewModel = viewModel,
                showTitle = false,
            )

            LibraryTab.PLAYLISTS -> PlaylistsScreen(
                uiState = uiState,
                viewModel = viewModel,
            )
        }
    }
}
