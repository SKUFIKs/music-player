package app.music

import android.Manifest
import android.content.pm.PackageManager
import android.os.Build
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import app.music.domain.AudioPlayerController
import app.music.ui.App
import org.koin.core.context.GlobalContext

class MainActivity : ComponentActivity() {
    private val audioPlayerController: AudioPlayerController by lazy {
        GlobalContext.get().get()
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        requestPlaybackNotificationPermission()
        enableEdgeToEdge()
        setContent {
            App()
        }
    }

    override fun onStart() {
        super.onStart()
        // Only UI progress polling follows the Activity lifecycle. Playback,
        // ExoPlayer and MediaSession stay alive independently in PlaybackService.
        audioPlayerController.setUiActive(true)
    }

    override fun onStop() {
        audioPlayerController.setUiActive(false)
        super.onStop()
    }

    private fun requestPlaybackNotificationPermission() {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU &&
            checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) !=
            PackageManager.PERMISSION_GRANTED
        ) {
            requestPermissions(
                arrayOf(Manifest.permission.POST_NOTIFICATIONS),
                NOTIFICATION_PERMISSION_REQUEST,
            )
        }
    }

    private companion object {
        const val NOTIFICATION_PERMISSION_REQUEST = 1001
    }
}
