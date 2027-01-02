package app.music.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.lifecycle.viewmodel.compose.viewModel
import app.music.domain.AudioPlayerController
import app.music.domain.AdminRepository
import app.music.domain.AppThemeMode
import app.music.domain.AuthRepository
import app.music.domain.MusicRepository
import app.music.domain.SettingsRepository
import app.music.domain.TrackDownloadManager
import app.music.extractor.AudioSourceProvider
import app.music.ui.screens.AuthScreen
import app.music.ui.screens.MainScaffold
import app.music.ui.screens.PlayerScreen
import app.music.ui.screens.SessionCheckingScreen
import app.music.ui.screens.SessionRestoreErrorScreen
import app.music.ui.components.AddToPlaylistDialog
import org.koin.compose.koinInject

@Composable
fun App() {
    val authRepository: AuthRepository = koinInject()
    val adminRepository: AdminRepository = koinInject()
    val settingsRepository: SettingsRepository = koinInject()
    val musicRepository: MusicRepository = koinInject()
    val audioSourceProvider: AudioSourceProvider = koinInject()
    val audioPlayerController: AudioPlayerController = koinInject()
    val trackDownloadManager: TrackDownloadManager = koinInject()

    val appViewModel = viewModel<AppViewModel> {
        AppViewModel(
            authRepository = authRepository,
            settingsRepository = settingsRepository,
            musicRepository = musicRepository,
            audioSourceProvider = audioSourceProvider,
            audioPlayerController = audioPlayerController,
            trackDownloadManager = trackDownloadManager,
            adminRepository = adminRepository,
        )
    }
    val uiState by appViewModel.uiState.collectAsState()
    val strings = remember(uiState.language) { stringsFor(uiState.language) }
    val darkTheme = when (uiState.themeMode) {
        AppThemeMode.SYSTEM -> isSystemInDarkTheme()
        AppThemeMode.LIGHT -> false
        AppThemeMode.DARK -> true
    }

    CompositionLocalProvider(LocalAppStrings provides strings) {
        MusicTheme(darkTheme = darkTheme) {
            PlatformSystemBarsEffect(darkTheme)
            val snackbarHostState = remember { SnackbarHostState() }

            LaunchedEffect(uiState.snackbarMessage) {
                val message = uiState.snackbarMessage ?: return@LaunchedEffect
                snackbarHostState.showSnackbar(
                    message = message,
                    withDismissAction = true,
                )
                appViewModel.consumeSnackbar(message)
            }

            Box(
                modifier = Modifier
                    .fillMaxSize()
                    .background(MaterialTheme.colorScheme.background),
            ) {
                when (val session = uiState.session) {
                    SessionUiState.Checking -> SessionCheckingScreen()
                    SessionUiState.LoggedOut -> AuthScreen(uiState, appViewModel)
                    is SessionUiState.RestoreError -> SessionRestoreErrorScreen(
                        message = session.message,
                        onRetry = appViewModel::retrySession,
                        onLogout = appViewModel::logoutFromRestoreError,
                    )
                    is SessionUiState.LoggedIn -> {
                        if (uiState.playerExpanded) {
                            PlayerScreen(uiState, appViewModel)
                        } else {
                            MainScaffold(uiState, appViewModel)
                        }
                    }
                }

                if (uiState.isLoggedIn) {
                    AddToPlaylistDialog(
                        state = uiState.addToPlaylist,
                        viewModel = appViewModel,
                    )
                }

                SnackbarHost(
                    hostState = snackbarHostState,
                    modifier = Modifier
                        .align(Alignment.BottomCenter)
                        .imePadding()
                        .navigationBarsPadding()
                        .padding(
                            start = 16.dp,
                            end = 16.dp,
                            bottom = snackbarBottomPadding(uiState),
                        ),
                )
            }
        }
    }
}

private fun snackbarBottomPadding(uiState: AppUiState): Dp = when {
    !uiState.isLoggedIn -> 16.dp
    uiState.playerExpanded -> 16.dp
    uiState.playback.currentTrack != null -> 152.dp
    else -> 96.dp
}
