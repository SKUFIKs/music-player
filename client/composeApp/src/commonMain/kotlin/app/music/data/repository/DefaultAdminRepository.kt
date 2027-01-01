package app.music.data.repository

import app.music.data.api.MusicApiClient
import app.music.data.api.toAdminInvite
import app.music.data.api.toDomain
import app.music.domain.AdminInvite
import app.music.domain.AdminInvitePage
import app.music.domain.AdminOverview
import app.music.domain.AdminRepository

class DefaultAdminRepository(
    private val api: MusicApiClient,
) : AdminRepository {

    override suspend fun overview(days: Int): AdminOverview =
        api.adminOverview(days).toDomain()

    override suspend fun invites(limit: Int, offset: Int): AdminInvitePage =
        api.adminInvites(limit = limit, offset = offset).toDomain()

    override suspend fun createInvite(expiresInHours: Long): AdminInvite =
        api.createInvite(expiresInHours).toAdminInvite()
}
