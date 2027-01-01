package app.music.player

import android.app.NotificationChannel
import android.app.NotificationManager
import android.content.Intent
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.util.Log
import androidx.annotation.OptIn
import androidx.media3.common.AudioAttributes
import androidx.media3.common.C
import androidx.media3.common.ForwardingPlayer
import androidx.media3.common.PlaybackException
import androidx.media3.common.Player
import androidx.media3.common.util.UnstableApi
import androidx.media3.datasource.DefaultDataSource
import androidx.media3.datasource.okhttp.OkHttpDataSource
import androidx.media3.exoplayer.DefaultLoadControl
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.exoplayer.source.DefaultMediaSourceFactory
import androidx.media3.session.DefaultMediaNotificationProvider
import androidx.media3.session.CommandButton
import androidx.media3.session.MediaSession
import androidx.media3.session.MediaSessionService
import androidx.media3.session.SessionCommand
import androidx.media3.session.SessionResult
import com.google.common.util.concurrent.Futures
import com.google.common.util.concurrent.ListenableFuture
import app.music.R
import app.music.data.api.AuthorizedHttpClient
import app.music.domain.MusicRepository
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.launch
import org.koin.core.context.GlobalContext

@OptIn(UnstableApi::class)
class PlaybackService : MediaSessionService() {
    private var player: ExoPlayer? = null
    private var mediaSession: MediaSession? = null
    private val mainHandler = Handler(Looper.getMainLooper())
    private val serviceScope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private val musicRepository: MusicRepository by lazy {
        GlobalContext.get().get()
    }

    @Volatile
    private var likeRequestInFlight = false

    override fun onCreate() {
        super.onCreate()
        ensureNotificationChannel()

        // DefaultDataSource routes file:// downloads through FileDataSource and
        // only HTTP(S) relays through the authorized OkHttp client (Bearer JWT
        // on every Range request, refreshed on 401).
        val authorizedClient = GlobalContext.get().get<AuthorizedHttpClient>().client
        val httpDataSourceFactory = OkHttpDataSource.Factory(authorizedClient)
        val dataSourceFactory = DefaultDataSource.Factory(this, httpDataSourceFactory)
        val mediaSourceFactory = DefaultMediaSourceFactory(dataSourceFactory)
        val audioAttributes = AudioAttributes.Builder()
            .setUsage(C.USAGE_MEDIA)
            .setContentType(C.AUDIO_CONTENT_TYPE_MUSIC)
            .build()
        val loadControl = DefaultLoadControl.Builder()
            .setBufferDurationsMs(
                /* minBufferMs = */ 30_000,
                /* maxBufferMs = */ 60_000,
                /* bufferForPlaybackMs = */ 2_500,
                /* bufferForPlaybackAfterRebufferMs = */ 5_000,
            )
            .setPrioritizeTimeOverSizeThresholds(true)
            .build()

        val exoPlayer = ExoPlayer.Builder(this)
            .setMediaSourceFactory(mediaSourceFactory)
            .setAudioAttributes(audioAttributes, true)
            .setLoadControl(loadControl)
            .setWakeMode(C.WAKE_MODE_NETWORK)
            .setHandleAudioBecomingNoisy(true)
            .build()
        exoPlayer.addListener(
            object : Player.Listener {
                override fun onPlayerError(error: PlaybackException) {
                    Log.e(
                        TAG,
                        "PlaybackException code=${error.errorCodeName} message=${error.message}",
                        error,
                    )
                }
            },
        )
        player = exoPlayer

        // The controller owns the queue and resolves the next URL itself. Advertise
        // seek-to-next/previous to MediaSession so the system notification keeps
        // its transport buttons even though ExoPlayer holds one resolved item.
        val sessionPlayer = object : ForwardingPlayer(exoPlayer) {
            override fun getAvailableCommands(): Player.Commands =
                super.getAvailableCommands()
                    .buildUpon()
                    .addAll(
                        Player.COMMAND_SEEK_TO_NEXT,
                        Player.COMMAND_SEEK_TO_NEXT_MEDIA_ITEM,
                        Player.COMMAND_SEEK_TO_PREVIOUS,
                        Player.COMMAND_SEEK_TO_PREVIOUS_MEDIA_ITEM,
                    )
                    .build()

            override fun hasNext(): Boolean = true
            override fun hasNextMediaItem(): Boolean = true
            override fun hasPreviousMediaItem(): Boolean = true
        }
        val session = MediaSession.Builder(this, sessionPlayer)
            .setCallback(TransportCallback())
            .build()
        mediaSession = session

        setMediaNotificationProvider(
            DefaultMediaNotificationProvider.Builder(this)
                .setChannelId(PLAYBACK_CHANNEL_ID)
                .setChannelName(R.string.playback_channel_name)
                .build(),
        )

        PlaybackNavigationDispatcher.setLikeStateListener { state ->
            if (Looper.myLooper() == Looper.getMainLooper()) {
                updateMediaButtonLayout(state)
            } else {
                mainHandler.post { updateMediaButtonLayout(state) }
            }
        }
    }

    private fun updateMediaButtonLayout(state: PlaybackLikeState) {
        val layout = buildMediaButtonLayout(state)
        mediaSession?.setMediaButtonPreferences(layout)
        mediaSession?.setCustomLayout(layout)
    }

    override fun onGetSession(controllerInfo: MediaSession.ControllerInfo): MediaSession? =
        mediaSession

    override fun onTaskRemoved(rootIntent: Intent?) {
        val currentPlayer = player
        if (currentPlayer == null || !currentPlayer.playWhenReady) {
            stopSelf()
        } else {
            currentPlayer.pause()
        }
        super.onTaskRemoved(rootIntent)
    }

    override fun onDestroy() {
        PlaybackNavigationDispatcher.setLikeStateListener(null)
        serviceScope.cancel()
        mediaSession?.release()
        mediaSession = null
        player?.release()
        player = null
        super.onDestroy()
    }

    private fun ensureNotificationChannel() {
        val manager = getSystemService(NotificationManager::class.java)
        if (manager.getNotificationChannel(PLAYBACK_CHANNEL_ID) == null) {
            val channel = NotificationChannel(
                PLAYBACK_CHANNEL_ID,
                getString(R.string.playback_channel_name),
                NotificationManager.IMPORTANCE_LOW,
            )
            manager.createNotificationChannel(channel)
        }
    }

    private inner class TransportCallback : MediaSession.Callback {
        override fun onConnect(
            session: MediaSession,
            controller: MediaSession.ControllerInfo,
        ): MediaSession.ConnectionResult {
            val layout = buildMediaButtonLayout(
                PlaybackNavigationDispatcher.currentLikeState(),
            )
            val sessionCommands = MediaSession.ConnectionResult.DEFAULT_SESSION_COMMANDS
                .buildUpon()
                .add(TOGGLE_LIKE_COMMAND)
                .build()
            val playerCommands = MediaSession.ConnectionResult.DEFAULT_PLAYER_COMMANDS
                .buildUpon()
                .addAll(
                    Player.COMMAND_SEEK_TO_NEXT,
                    Player.COMMAND_SEEK_TO_NEXT_MEDIA_ITEM,
                    Player.COMMAND_SEEK_TO_PREVIOUS,
                    Player.COMMAND_SEEK_TO_PREVIOUS_MEDIA_ITEM,
                )
                .build()
            return MediaSession.ConnectionResult.AcceptedResultBuilder(session)
                .setAvailableSessionCommands(sessionCommands)
                .setAvailablePlayerCommands(playerCommands)
                .setCustomLayout(layout)
                .setMediaButtonPreferences(layout)
                .build()
        }

        override fun onCustomCommand(
            session: MediaSession,
            controller: MediaSession.ControllerInfo,
            customCommand: SessionCommand,
            args: Bundle,
        ): ListenableFuture<SessionResult> {
            if (customCommand.customAction == ACTION_TOGGLE_LIKE) {
                val handled = PlaybackNavigationDispatcher.requestToggleLike() ||
                    toggleLikeInBackground()
                val code = if (handled) {
                    SessionResult.RESULT_SUCCESS
                } else {
                    SessionResult.RESULT_ERROR_NOT_SUPPORTED
                }
                return Futures.immediateFuture(SessionResult(code))
            }
            return super.onCustomCommand(session, controller, customCommand, args)
        }

        private fun toggleLikeInBackground(): Boolean {
            val state = PlaybackNavigationDispatcher.currentLikeState()
            val trackId = state.trackId?.takeIf(String::isNotBlank) ?: return false
            if (!state.enabled || likeRequestInFlight) return false
            likeRequestInFlight = true
            val nextReaction = if (state.liked) 0 else 1
            PlaybackNavigationDispatcher.updateLikeState(
                liked = nextReaction == 1,
                enabled = false,
                trackId = trackId,
                recommendationId = state.recommendationId,
            )
            serviceScope.launch {
                try {
                    musicRepository.setReaction(
                        trackId = trackId,
                        reaction = nextReaction,
                        recommendationId = state.recommendationId,
                    )
                    likeRequestInFlight = false
                    PlaybackNavigationDispatcher.updateLikeState(
                        liked = nextReaction == 1,
                        enabled = true,
                        trackId = trackId,
                        recommendationId = state.recommendationId,
                    )
                } catch (cancelled: CancellationException) {
                    likeRequestInFlight = false
                    throw cancelled
                } catch (_: Throwable) {
                    likeRequestInFlight = false
                    PlaybackNavigationDispatcher.updateLikeState(
                        liked = state.liked,
                        enabled = true,
                        trackId = trackId,
                        recommendationId = state.recommendationId,
                    )
                }
            }
            return true
        }

        @Suppress("DEPRECATION", "OVERRIDE_DEPRECATION")
        override fun onPlayerCommandRequest(
            session: MediaSession,
            controller: MediaSession.ControllerInfo,
            playerCommand: Int,
        ): Int {
            val handled = when (playerCommand) {
                Player.COMMAND_SEEK_TO_NEXT,
                Player.COMMAND_SEEK_TO_NEXT_MEDIA_ITEM,
                Player.COMMAND_SEEK_TO_NEXT_WINDOW,
                -> PlaybackNavigationDispatcher.requestNext()

                Player.COMMAND_SEEK_TO_PREVIOUS,
                Player.COMMAND_SEEK_TO_PREVIOUS_MEDIA_ITEM,
                Player.COMMAND_SEEK_TO_PREVIOUS_WINDOW,
                -> PlaybackNavigationDispatcher.requestPrevious()

                else -> false
            }
            return if (handled) {
                // The controller owns queue navigation and fresh URL resolution;
                // reject ExoPlayer's single-item seek-to-next/previous command.
                SessionResult.RESULT_ERROR_NOT_SUPPORTED
            } else {
                super.onPlayerCommandRequest(session, controller, playerCommand)
            }
        }
    }

    private companion object {
        const val TAG = "PlaybackService"
        const val PLAYBACK_CHANNEL_ID = "music_playback"
    }
}

private const val ACTION_TOGGLE_LIKE = "app.music.action.TOGGLE_LIKE"
private val TOGGLE_LIKE_COMMAND = SessionCommand(ACTION_TOGGLE_LIKE, Bundle.EMPTY)

private fun buildMediaButtonLayout(state: PlaybackLikeState): List<CommandButton> {
    val previous = CommandButton.Builder(CommandButton.ICON_PREVIOUS)
        .setPlayerCommand(Player.COMMAND_SEEK_TO_PREVIOUS)
        .setDisplayName("Предыдущий трек")
        .setSlots(CommandButton.SLOT_BACK)
        .build()
    val next = CommandButton.Builder(CommandButton.ICON_NEXT)
        .setPlayerCommand(Player.COMMAND_SEEK_TO_NEXT)
        .setDisplayName("Следующий трек")
        .setSlots(CommandButton.SLOT_FORWARD)
        .build()
    val like = CommandButton.Builder(
        if (state.liked) {
            CommandButton.ICON_HEART_FILLED
        } else {
            CommandButton.ICON_HEART_UNFILLED
        },
    )
        .setSessionCommand(TOGGLE_LIKE_COMMAND)
        .setDisplayName(
            when {
                !state.enabled -> "Нравится"
                state.liked -> "Убрать из понравившихся"
                else -> "Добавить в понравившиеся"
            },
        )
        .setEnabled(state.enabled)
        .setSlots(CommandButton.SLOT_FORWARD_SECONDARY)
        .build()
    return listOf(previous, next, like)
}
