//! Browser artifacts go to fresh, private files. FFmpeg reads only the tab's
//! JPEG frames over stdin. A slow encoder drops frames instead of blocking GPUI.
use base64::{Engine, engine::general_purpose::STANDARD};
use futures::channel::oneshot;
use std::{
    io::Write,
    path::PathBuf,
    process::{Command, Stdio},
    sync::mpsc::{SyncSender, TrySendError, sync_channel},
    time::Duration,
};
use tempfile::{Builder, NamedTempFile};

fn artifact(ext: &str) -> Result<NamedTempFile, String> {
    Builder::new().prefix("zoes-browser-").suffix(ext).tempfile().map_err(|e| e.to_string())
}

fn keep(file: NamedTempFile) -> Result<PathBuf, String> {
    file.keep().map(|(_, path)| path).map_err(|e| e.to_string())
}

pub fn save_png(data: String) -> Result<PathBuf, String> {
    let mut file = artifact(".png")?;
    let bytes = STANDARD.decode(data).map_err(|e| e.to_string())?;
    file.write_all(&bytes).map_err(|e| e.to_string())?;
    keep(file)
}

// Sample several positions even on a short pointer move.
const FPS: u64 = 12;
pub const FRAME_INTERVAL: Duration = Duration::from_nanos(1_000_000_000 / FPS);

pub struct Clip {
    frames: SyncSender<String>,
    done: oneshot::Receiver<Result<NamedTempFile, String>>,
}

impl Clip {
    /// Launch on a worker thread. Unless finish is called, the temporary MP4 is discarded.
    pub fn start() -> Result<Self, String> {
        let file = artifact(".mp4")?;
        // Finder launches without the usual Homebrew directories on PATH.
        #[cfg(target_os = "macos")]
        let executable = ["/opt/homebrew/bin/ffmpeg", "/usr/local/bin/ffmpeg"].into_iter().find(|p| std::path::Path::new(p).is_file()).unwrap_or("ffmpeg");
        #[cfg(not(target_os = "macos"))]
        let executable = "ffmpeg";
        let mut child = Command::new(executable)
            .args([
                "-nostdin",
                "-v",
                "error",
                "-f",
                "image2pipe",
                "-framerate",
                &FPS.to_string(),
                "-vcodec",
                "mjpeg",
                "-i",
                "pipe:0",
                "-vf",
                "pad=ceil(iw/2)*2:ceil(ih/2)*2",
                "-c:v",
                "libx264",
                "-threads",
                "2",
                "-preset",
                "veryfast",
                "-pix_fmt",
                "yuv420p",
                "-movflags",
                "+faststart",
                "-f",
                "mp4",
                "-y",
            ])
            .arg(file.path())
            .stdin(Stdio::piped())
            .stdout(Stdio::null())
            .stderr(Stdio::null())
            .spawn()
            .map_err(|e| format!("Recording requires FFmpeg: {e}"))?;
        let mut input = child.stdin.take().ok_or("Missing FFmpeg input")?;
        let (frames, rx) = sync_channel::<String>(2);
        let (tx, done) = oneshot::channel();
        std::thread::spawn(move || {
            let mut count = 0;
            while let Ok(frame) = rx.recv_timeout(Duration::from_secs(6)) {
                let Ok(jpeg) = STANDARD.decode(frame) else { break };
                if input.write_all(&jpeg).is_err() {
                    break;
                }
                count += 1;
            }
            drop(input);
            let ok = child.wait().is_ok_and(|status| status.success());
            let _ = tx.send(if ok && count > 0 { Ok(file) } else { Err("No video. Check that FFmpeg supports libx264.".into()) });
        });
        Ok(Self { frames, done })
    }

    pub fn push(&self, frame: String) -> bool {
        !matches!(self.frames.try_send(frame), Err(TrySendError::Disconnected(_)))
    }

    pub async fn finish(self) -> Result<PathBuf, String> {
        drop(self.frames);
        let file = self.done.await.map_err(|_| "Encoder stopped")??;
        keep(file)
    }
}
