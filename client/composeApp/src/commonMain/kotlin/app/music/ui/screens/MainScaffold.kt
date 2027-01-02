package app.music.ui.screens

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.AdminPanelSettings
import androidx.compose.material.icons.rounded.LibraryMusic
import androidx.compose.material.icons.rounded.Search
import androidx.compose.material.icons.rounded.Settings
import androidx.compose.material.icons.rounded.Waves
import androidx.compose.material3.Icon
import androidx.compose.material3.NavigationBar
import androidx.compose.material3.NavigationBarItem
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.ImageVector
import app.music.navigation.AppDestination
import app.music.ui.AppUiState
import app.music.ui.AppViewModel
import app.music.ui.LocalAppStrings
import app.music.ui.components.MiniPlayer

@Composable
fun MainScaffold(
    uiState: AppUiState,
    viewModel: AppViewModel,
) {
    val strings = LocalAppStrings.current
    Scaffold(
        modifier = Modifier.fillMaxSize(),
        contentWindowInsets = WindowInsets.safeDrawing,
        bottomBar = {
            Column {
                if (uiState.playback.currentTrack != null) {
                    MiniPlayer(
                        uiState = uiState,
                        onOpen = viewModel::openPlayer,
                        onTogglePlayPause = viewModel::togglePlayPause,
                        onNext = viewModel::next,
                    )
                }
                NavigationBar {
                    AppDestination.entries
                        .filter { it != AppDestination.ADMIN || uiState.isAdmin }
                        .forEach { destination ->
                            val label = destinationLabel(destination, strings)
                            NavigationBarItem(
                                selected = uiState.destination == destination,
                                onClick = { viewModel.selectDestination(destination) },
                                icon = {
                                    Icon(
                                        imageVector = destinationIcon(destination),
                                        contentDescription = label,
                                    )
                                },
                                label = { Text(label) },
                            )
                        }
                }
            }
        },
    ) { innerPadding ->
        Box(
            modifier = Modifier
                .fillMaxSize()
                .padding(innerPadding),
        ) {
            when (uiState.destination) {
                AppDestination.WAVE -> WaveScreen(uiState, viewModel)
                AppDestination.SEARCH -> SearchScreen(uiState, viewModel)
                AppDestination.LIBRARY -> MediaLibraryScreen(uiState, viewModel)
                AppDestination.ADMIN -> AdminScreen(uiState, viewModel)
                AppDestination.SETTINGS -> SettingsScreen(uiState, viewModel)
            }
        }
    }
}

private fun destinationLabel(
    destination: AppDestination,
    strings: app.music.ui.AppStrings,
): String = when (destination) {
    AppDestination.WAVE -> strings.nav.wave
    AppDestination.SEARCH -> strings.nav.search
    AppDestination.LIBRARY -> strings.nav.library
    AppDestination.ADMIN -> strings.nav.admin
    AppDestination.SETTINGS -> strings.nav.settings
}

private fun destinationIcon(destination: AppDestination): ImageVector = when (destination) {
    AppDestination.WAVE -> Icons.Rounded.Waves
    AppDestination.SEARCH -> Icons.Rounded.Search
    AppDestination.LIBRARY -> Icons.Rounded.LibraryMusic
    AppDestination.ADMIN -> Icons.Rounded.AdminPanelSettings
    AppDestination.SETTINGS -> Icons.Rounded.Settings
}
