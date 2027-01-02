package app.music.player

import app.music.domain.AppLanguage
import kotlin.test.AfterTest
import kotlin.test.BeforeTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class PlaybackNavigationDispatcherTest {

    @BeforeTest
    fun setUp() {
        PlaybackNavigationDispatcher.resetForTests()
    }

    @AfterTest
    fun tearDown() {
        PlaybackNavigationDispatcher.resetForTests()
    }

    @Test
    fun likeStateListenerReceivesInitialStateAndOnlyRealChanges() {
        val states = mutableListOf<PlaybackLikeState>()
        PlaybackNavigationDispatcher.setLikeStateListener { states += it }

        PlaybackNavigationDispatcher.updateLikeState(liked = true, enabled = true)
        PlaybackNavigationDispatcher.updateLikeState(liked = true, enabled = true)
        PlaybackNavigationDispatcher.updateLikeState(liked = false, enabled = false)

        assertEquals(
            listOf(
                PlaybackLikeState(liked = false, enabled = false),
                PlaybackLikeState(liked = true, enabled = true),
                PlaybackLikeState(liked = false, enabled = false),
            ),
            states,
        )
    }

    @Test
    fun navigationAndLikeRequestsDelegateToRegisteredHandlers() {
        var next = 0
        var previous = 0
        var toggles = 0
        PlaybackNavigationDispatcher.register(
            next = { next++ },
            previous = { previous++ },
        )
        PlaybackNavigationDispatcher.registerToggleLike {
            toggles++
            true
        }

        assertTrue(PlaybackNavigationDispatcher.requestNext())
        assertTrue(PlaybackNavigationDispatcher.requestPrevious())
        assertTrue(PlaybackNavigationDispatcher.requestToggleLike())
        assertEquals(1, next)
        assertEquals(1, previous)
        assertEquals(1, toggles)

        PlaybackNavigationDispatcher.registerToggleLike(null)
        assertFalse(PlaybackNavigationDispatcher.requestToggleLike())
    }

    @Test
    fun dislikeRequestAndDisplayStateDelegateToRegisteredHandlers() {
        var dislikes = 0
        PlaybackNavigationDispatcher.registerDislikeAndSkip {
            dislikes++
            true
        }
        PlaybackNavigationDispatcher.updateLikeState(
            liked = false,
            enabled = true,
            trackId = "track-1",
            recommendationId = "reco-1",
            disliked = true,
            language = AppLanguage.ENGLISH,
        )

        assertTrue(PlaybackNavigationDispatcher.requestDislikeAndSkip())
        assertEquals(1, dislikes)
        val state = PlaybackNavigationDispatcher.currentLikeState()
        assertTrue(state.disliked)
        assertEquals("track-1", state.trackId)
        assertEquals("reco-1", state.recommendationId)
        assertEquals(AppLanguage.ENGLISH, state.language)

        PlaybackNavigationDispatcher.registerDislikeAndSkip(null)
        assertFalse(PlaybackNavigationDispatcher.requestDislikeAndSkip())
    }
}
