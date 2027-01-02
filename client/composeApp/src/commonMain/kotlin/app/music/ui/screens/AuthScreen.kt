package app.music.ui.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.systemBarsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.ErrorOutline
import androidx.compose.material.icons.rounded.MusicNote
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.FilterChip
import androidx.compose.material3.Icon
import androidx.compose.material3.LocalContentColor
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import app.music.ui.AppUiState
import app.music.ui.AppViewModel
import app.music.ui.AuthMode
import app.music.ui.LocalAppStrings
import app.music.ui.components.ConnectionSettingsCard
import app.music.ui.components.InlineNoticeBanner

@Composable
fun AuthScreen(
    uiState: AppUiState,
    viewModel: AppViewModel,
) {
    val strings = LocalAppStrings.current
    val form = uiState.authForm
    val focusManager = LocalFocusManager.current
    val scrollState = rememberScrollState()
    val isRegister = form.mode == AuthMode.REGISTER
    val submit = {
        focusManager.clearFocus()
        viewModel.submitAuth()
    }

    Column(
        modifier = Modifier
            .fillMaxSize()
            .background(MaterialTheme.colorScheme.background)
            .systemBarsPadding()
            .imePadding()
            .verticalScroll(scrollState)
            .padding(horizontal = 24.dp, vertical = 20.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Spacer(Modifier.height(20.dp))
        Surface(
            shape = CircleShape,
            color = MaterialTheme.colorScheme.primaryContainer,
            modifier = Modifier.size(76.dp),
        ) {
            Box(contentAlignment = Alignment.Center) {
                Icon(
                    imageVector = Icons.Rounded.MusicNote,
                    contentDescription = null,
                    modifier = Modifier.size(40.dp),
                    tint = MaterialTheme.colorScheme.onPrimaryContainer,
                )
            }
        }
        Spacer(Modifier.height(16.dp))
        Text(
            text = "Music Player",
            style = MaterialTheme.typography.headlineMedium,
            fontWeight = FontWeight.Bold,
            color = MaterialTheme.colorScheme.onBackground,
        )
        Spacer(Modifier.height(6.dp))
        Text(
            text = if (isRegister) {
                strings.auth.registerSubtitle
            } else {
                strings.auth.loginSubtitle
            },
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            textAlign = TextAlign.Center,
        )

        uiState.authNotice?.let { notice ->
            Spacer(Modifier.height(16.dp))
            InlineNoticeBanner(
                message = notice,
                isError = true,
            )
        }

        Spacer(Modifier.height(24.dp))
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            AuthMode.entries.forEach { mode ->
                FilterChip(
                    selected = form.mode == mode,
                    onClick = { viewModel.onAuthModeChange(mode) },
                    enabled = !form.isSubmitting,
                    label = {
                        Text(
                            if (mode == AuthMode.LOGIN) {
                                strings.auth.loginTab
                            } else {
                                strings.auth.registerTab
                            },
                        )
                    },
                    modifier = Modifier.weight(1f),
                )
            }
        }

        Spacer(Modifier.height(12.dp))
        OutlinedTextField(
            value = form.username,
            onValueChange = viewModel::onAuthUsernameChange,
            modifier = Modifier.fillMaxWidth(),
            enabled = !form.isSubmitting,
            singleLine = true,
            label = { Text(strings.auth.usernameLabel) },
            keyboardOptions = KeyboardOptions(imeAction = ImeAction.Next),
        )
        Spacer(Modifier.height(10.dp))
        OutlinedTextField(
            value = form.password,
            onValueChange = viewModel::onAuthPasswordChange,
            modifier = Modifier.fillMaxWidth(),
            enabled = !form.isSubmitting,
            singleLine = true,
            label = { Text(strings.auth.passwordLabel) },
            visualTransformation = PasswordVisualTransformation(),
            keyboardOptions = KeyboardOptions(
                keyboardType = KeyboardType.Password,
                imeAction = if (isRegister) ImeAction.Next else ImeAction.Done,
            ),
            keyboardActions = KeyboardActions(
                onDone = { if (!isRegister) submit() },
            ),
        )
        if (isRegister) {
            Spacer(Modifier.height(10.dp))
            OutlinedTextField(
                value = form.inviteCode,
                onValueChange = viewModel::onAuthInviteCodeChange,
                modifier = Modifier.fillMaxWidth(),
                enabled = !form.isSubmitting,
                singleLine = true,
                label = { Text(strings.auth.inviteLabel) },
                keyboardOptions = KeyboardOptions(imeAction = ImeAction.Done),
                keyboardActions = KeyboardActions(onDone = { submit() }),
            )
        }

        if (form.error != null) {
            Spacer(Modifier.height(12.dp))
            InlineNoticeBanner(
                message = form.error,
                isError = true,
            )
        }

        Spacer(Modifier.height(16.dp))
        Button(
            onClick = submit,
            enabled = !form.isSubmitting,
            modifier = Modifier
                .fillMaxWidth()
                .height(52.dp),
            shape = RoundedCornerShape(16.dp),
        ) {
            if (form.isSubmitting) {
                CircularProgressIndicator(
                    modifier = Modifier.size(20.dp),
                    strokeWidth = 2.dp,
                    color = LocalContentColor.current,
                )
                Spacer(Modifier.size(10.dp))
                Text(strings.auth.submitting)
            } else {
                Text(
                    if (isRegister) {
                        strings.auth.registerButton
                    } else {
                        strings.auth.loginButton
                    },
                )
            }
        }

        Spacer(Modifier.height(20.dp))
        ConnectionSettingsCard(
            draft = uiState.settingsDraft,
            enabled = !form.isSubmitting,
            onServerUrlChange = viewModel::onServerUrlChange,
        )
        Spacer(Modifier.height(24.dp))
    }
}

@Composable
fun SessionCheckingScreen() {
    val strings = LocalAppStrings.current
    Box(
        modifier = Modifier
            .fillMaxSize()
            .background(MaterialTheme.colorScheme.background)
            .systemBarsPadding(),
        contentAlignment = Alignment.Center,
    ) {
        Column(
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(14.dp),
        ) {
            CircularProgressIndicator()
            Text(
                text = strings.auth.checkingSession,
                style = MaterialTheme.typography.bodyLarge,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}

@Composable
fun SessionRestoreErrorScreen(
    message: String,
    onRetry: () -> Unit,
    onLogout: () -> Unit,
) {
    val strings = LocalAppStrings.current
    Box(
        modifier = Modifier
            .fillMaxSize()
            .background(MaterialTheme.colorScheme.background)
            .systemBarsPadding()
            .padding(24.dp),
        contentAlignment = Alignment.Center,
    ) {
        Column(
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Icon(
                imageVector = Icons.Rounded.ErrorOutline,
                contentDescription = null,
                modifier = Modifier.size(56.dp),
                tint = MaterialTheme.colorScheme.error,
            )
            Text(
                text = strings.auth.checkFailedTitle,
                style = MaterialTheme.typography.titleLarge,
                fontWeight = FontWeight.SemiBold,
                textAlign = TextAlign.Center,
            )
            Text(
                text = message,
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                textAlign = TextAlign.Center,
            )
            Spacer(Modifier.height(4.dp))
            Button(
                onClick = onRetry,
                modifier = Modifier.fillMaxWidth(),
            ) {
                Text(strings.common.retry)
            }
            Text(
                text = strings.auth.checkHint,
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                textAlign = TextAlign.Center,
            )
            androidx.compose.material3.TextButton(
                onClick = onLogout,
                modifier = Modifier.fillMaxWidth(),
            ) {
                Text(strings.auth.logout)
            }
        }
    }
}
