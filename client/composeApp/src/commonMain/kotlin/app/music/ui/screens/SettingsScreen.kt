package app.music.ui.screens

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.Logout
import androidx.compose.material.icons.rounded.Person
import androidx.compose.material.icons.rounded.Save
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedCard
import androidx.compose.material3.RadioButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import app.music.domain.User
import app.music.domain.AppLanguage
import app.music.domain.AppThemeMode
import app.music.ui.AppStrings
import app.music.ui.AppUiState
import app.music.ui.AppViewModel
import app.music.ui.LocalAppStrings
import app.music.ui.components.ConnectionSettingsCard
import app.music.ui.components.InlineNoticeBanner

@Composable
fun SettingsScreen(
    uiState: AppUiState,
    viewModel: AppViewModel,
) {
    val strings = LocalAppStrings.current
    Column(
        modifier = Modifier
            .fillMaxSize()
            .imePadding()
            .verticalScroll(rememberScrollState())
            .padding(horizontal = 16.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Spacer(Modifier.height(8.dp))
        Text(
            text = strings.settings.title,
            style = MaterialTheme.typography.headlineSmall,
            fontWeight = FontWeight.Bold,
            modifier = Modifier.fillMaxWidth(),
        )
        Spacer(Modifier.height(12.dp))
        uiState.currentUser?.let { user ->
            AccountCard(user, strings)
            Spacer(Modifier.height(14.dp))
        }
        AppearanceSettingsCard(
            themeMode = uiState.themeMode,
            language = uiState.language,
            onThemeSelected = viewModel::selectThemeMode,
            onLanguageSelected = viewModel::selectLanguage,
        )
        Spacer(Modifier.height(14.dp))
        ConnectionSettingsCard(
            draft = uiState.settingsDraft,
            enabled = true,
            onServerUrlChange = viewModel::onServerUrlChange,
        )
        Spacer(Modifier.height(14.dp))
        Button(
            onClick = viewModel::saveSettings,
            modifier = Modifier
                .fillMaxWidth()
                .height(52.dp),
        ) {
            Icon(
                imageVector = Icons.Rounded.Save,
                contentDescription = null,
                modifier = Modifier.size(20.dp),
            )
            Spacer(Modifier.size(8.dp))
            Text(strings.settings.saveButton)
        }
        uiState.settingsMessage?.let { message ->
            Spacer(Modifier.height(12.dp))
            InlineNoticeBanner(
                message = message,
                isError = false,
            )
        }
        uiState.settingsError?.let { error ->
            Spacer(Modifier.height(12.dp))
            InlineNoticeBanner(
                message = error,
                isError = true,
            )
        }
        Spacer(Modifier.height(24.dp))
        OutlinedButton(
            onClick = viewModel::logout,
            modifier = Modifier
                .fillMaxWidth()
                .height(52.dp),
            colors = ButtonDefaults.outlinedButtonColors(
                contentColor = MaterialTheme.colorScheme.error,
            ),
        ) {
            Icon(
                imageVector = Icons.AutoMirrored.Rounded.Logout,
                contentDescription = null,
                modifier = Modifier.size(20.dp),
            )
            Spacer(Modifier.size(8.dp))
            Text(strings.settings.logoutButton)
        }
        Spacer(Modifier.height(24.dp))
    }
}

@Composable
private fun AppearanceSettingsCard(
    themeMode: AppThemeMode,
    language: AppLanguage,
    onThemeSelected: (AppThemeMode) -> Unit,
    onLanguageSelected: (AppLanguage) -> Unit,
) {
    val strings = LocalAppStrings.current
    OutlinedCard(modifier = Modifier.fillMaxWidth()) {
        Column(
            modifier = Modifier.padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Text(
                text = strings.settings.appearanceTitle,
                style = MaterialTheme.typography.titleMedium,
                fontWeight = FontWeight.SemiBold,
            )
            Text(
                text = strings.settings.themeTitle,
                style = MaterialTheme.typography.labelLarge,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            AppThemeMode.entries.forEach { mode ->
                val label = when (mode) {
                    AppThemeMode.SYSTEM -> strings.settings.themeSystem
                    AppThemeMode.LIGHT -> strings.settings.themeLight
                    AppThemeMode.DARK -> strings.settings.themeDark
                }
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clickable { onThemeSelected(mode) }
                        .padding(vertical = 2.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    RadioButton(
                        selected = themeMode == mode,
                        onClick = { onThemeSelected(mode) },
                    )
                    Spacer(Modifier.size(8.dp))
                    Text(text = label, style = MaterialTheme.typography.bodyLarge)
                }
            }
            Text(
                text = strings.settings.languageTitle,
                style = MaterialTheme.typography.labelLarge,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                LanguageChoice(
                    label = strings.settings.languageRussian,
                    selected = language == AppLanguage.RUSSIAN,
                    onClick = { onLanguageSelected(AppLanguage.RUSSIAN) },
                    modifier = Modifier.weight(1f),
                )
                LanguageChoice(
                    label = strings.settings.languageEnglish,
                    selected = language == AppLanguage.ENGLISH,
                    onClick = { onLanguageSelected(AppLanguage.ENGLISH) },
                    modifier = Modifier.weight(1f),
                )
            }
        }
    }
}

@Composable
private fun LanguageChoice(
    label: String,
    selected: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    Row(
        modifier = modifier
            .clickable(onClick = onClick)
            .padding(vertical = 2.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        RadioButton(selected = selected, onClick = onClick)
        Spacer(Modifier.size(6.dp))
        Text(text = label, style = MaterialTheme.typography.bodyMedium)
    }
}

@Composable
private fun AccountCard(user: User, strings: AppStrings) {
    OutlinedCard(modifier = Modifier.fillMaxWidth()) {
        Row(
            modifier = Modifier.padding(16.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Surface(
                shape = CircleShape,
                color = MaterialTheme.colorScheme.secondaryContainer,
                modifier = Modifier.size(46.dp),
            ) {
                Box(contentAlignment = Alignment.Center) {
                    Icon(
                        imageVector = Icons.Rounded.Person,
                        contentDescription = null,
                        tint = MaterialTheme.colorScheme.onSecondaryContainer,
                    )
                }
            }
            Column(modifier = Modifier.weight(1f)) {
                Text(
                    text = user.username,
                    style = MaterialTheme.typography.titleMedium,
                    fontWeight = FontWeight.SemiBold,
                )
                Text(
                    text = if (user.role.equals("admin", ignoreCase = true)) {
                        strings.settings.accountRoleAdmin
                    } else {
                        strings.settings.accountRoleUser
                    },
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }
    }
}
