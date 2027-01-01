package app.music.ui.components

import androidx.compose.foundation.layout.size
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Download
import androidx.compose.material.icons.rounded.DownloadDone
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.dp
import app.music.domain.TrackDownload
import app.music.domain.TrackDownloadStatus

@Composable
fun TrackDownloadButton(
    download: TrackDownload?,
    onClick: (() -> Unit)?,
    modifier: Modifier = Modifier,
    idleTint: Color = MaterialTheme.colorScheme.onSurfaceVariant,
) {
    if (onClick == null) return
    IconButton(
        onClick = onClick,
        modifier = modifier.size(42.dp),
    ) {
        when (download?.status) {
            TrackDownloadStatus.QUEUED -> {
                CircularProgressIndicator(
                    modifier = Modifier.size(20.dp),
                    strokeWidth = 2.dp,
                    color = idleTint.copy(alpha = 0.6f),
                )
            }

            TrackDownloadStatus.DOWNLOADING -> {
                val progress = download.progress
                if (progress != null) {
                    CircularProgressIndicator(
                        progress = { progress },
                        modifier = Modifier.size(22.dp),
                        strokeWidth = 2.5.dp,
                    )
                } else {
                    CircularProgressIndicator(
                        modifier = Modifier.size(20.dp),
                        strokeWidth = 2.dp,
                    )
                }
            }

            TrackDownloadStatus.DOWNLOADED -> {
                Icon(
                    imageVector = Icons.Rounded.DownloadDone,
                    contentDescription = "Трек скачан. Удалить скачанную копию",
                    tint = MaterialTheme.colorScheme.primary,
                )
            }

            TrackDownloadStatus.FAILED -> {
                Icon(
                    imageVector = Icons.Rounded.Refresh,
                    contentDescription = "Не удалось скачать трек. Повторить",
                    tint = MaterialTheme.colorScheme.error,
                )
            }

            null -> {
                Icon(
                    imageVector = Icons.Rounded.Download,
                    contentDescription = "Скачать трек",
                    tint = idleTint,
                )
            }
        }
    }
}
