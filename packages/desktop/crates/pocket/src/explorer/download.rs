use crate::desktop::Desktop;
use crate::fs::fs_for;
use crate::util::basename;
use gpui_kit::*;
use std::fs::File;
use std::io;
use std::path::{Path, PathBuf};

/// Saves the file at `key`, on its host, into `dir` under its own name or the next one free there; where it landed.
fn download(key: &str, dir: &Path) -> io::Result<PathBuf> {
    std::fs::create_dir_all(dir)?;
    let (to, mut file) = reserve(dir, &web::download_name(key))?;
    let saved = fs_for(key).copy(Path::new(key), &mut file);
    if saved.is_err() {
        std::fs::remove_file(&to).ok();
    }
    saved.map(|()| to)
}

/// The next free `name` in `dir`, made there at once so two downloads at a time never share one.
fn reserve(dir: &Path, name: &str) -> io::Result<(PathBuf, File)> {
    loop {
        let to = web::free_path(dir, name, |p| p.symlink_metadata().is_ok());
        match File::create_new(&to) {
            Ok(file) => return Ok((to, file)),
            Err(e) if e.kind() == io::ErrorKind::AlreadyExists => {}
            Err(e) => return Err(e),
        }
    }
}

impl Desktop {
    pub(crate) fn download_file(&mut self, key: String, cx: &mut Context<Self>) {
        let name = basename(&key);
        self.downloaded(web::Download::Started(name.clone()), cx);
        let dir = crate::browser::ask::downloads_dir();
        let saving = cx.background_spawn(async move { download(&key, &dir) });
        cx.spawn(async move |this, cx| {
            let saved = saving.await.map_or(web::Download::Failed(name), web::Download::Saved);
            this.update(cx, |d, cx| d.downloaded(saved, cx)).ok();
        })
        .detach();
    }
}

#[cfg(test)]
mod tests {
    use super::download;

    #[test]
    fn a_download_keeps_its_name_and_a_second_one_takes_the_next_free() {
        let dir = std::env::temp_dir().join(format!("pocket-download-{}", std::process::id()));
        let from = dir.join("out").join("Q3 report.pdf");
        std::fs::create_dir_all(from.parent().unwrap()).unwrap();
        std::fs::write(&from, b"%PDF-1.7").unwrap();
        let downloads = dir.join("Downloads");
        let first = download(&from.to_string_lossy(), &downloads).unwrap();
        let second = download(&from.to_string_lossy(), &downloads).unwrap();
        assert_eq!((first.clone(), second), (downloads.join("Q3 report.pdf"), downloads.join("Q3 report (1).pdf")));
        assert_eq!(std::fs::read(first).unwrap(), b"%PDF-1.7");
        assert!(download(&dir.join("missing.pdf").to_string_lossy(), &downloads).is_err());
        assert!(!downloads.join("missing.pdf").exists());
        std::fs::remove_dir_all(dir).unwrap();
    }
}
