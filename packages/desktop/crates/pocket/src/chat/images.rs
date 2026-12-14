use super::pages::Embeds;
use super::transcript::{View, ViewEvent};
use crate::lightbox::{Gallery, Lightbox, Loaded, Picture, sizes_of};
use gpui_kit::base::text::{MarkdownNode, MarkdownParseContext, MarkdownPlugin, markdown_ast};
use gpui_kit::*;
use std::cell::RefCell;
use std::collections::HashMap;
use std::path::{Path, PathBuf};
use std::rc::Rc;
use theme::*;
use url::Url;

/// Where each picture of a group was last drawn, for the preview to grow out of it.
pub(crate) type Drawn = Rc<RefCell<HashMap<(SharedString, usize), Bounds<Pixels>>>>;

/// A chat's preview of its images: those a prompt attached, a tool read and a reply showed.
#[derive(Default)]
pub(crate) struct Images {
    pub(crate) lightbox: Option<Lightbox>,
    /// Each previewed file's size in pixels, `None` once it can't be read.
    sizes: HashMap<PathBuf, Option<(f32, f32)>>,
    pub(crate) drawn: Drawn,
}

/// Opens a chat's images and pages; `local` says whether its files are on this machine.
#[derive(Clone)]
pub(crate) struct Opener {
    view: WeakEntity<View>,
    drawn: Drawn,
    pub(crate) embeds: Embeds,
    pub(crate) local: bool,
}

impl Opener {
    pub(crate) fn new(cx: &Context<View>, drawn: Drawn, embeds: Embeds, local: bool) -> Self {
        Self { view: cx.weak_entity(), drawn, embeds, local }
    }

    pub(crate) fn view(&self) -> WeakEntity<View> {
        self.view.clone()
    }

    pub(crate) fn preview_page(&self, page: chat::Preview, cx: &mut App) {
        _ = self.view.update(cx, |_, cx| cx.emit(ViewEvent::PreviewPage(page)));
    }

    /// `child` drawn as picture `at` of `group`, a click on it previewing `pictures` from there.
    pub(crate) fn wrap(&self, group: &SharedString, pictures: &[Picture], at: usize, child: impl IntoElement) -> Stateful<Div> {
        let (drawn, key) = (self.drawn.clone(), (group.clone(), at));
        let probe = canvas(move |b, _, _| _ = drawn.borrow_mut().insert(key.clone(), b), |_, _, _, _| {}).absolute().inset_0();
        let (view, group, pictures) = (self.view.clone(), group.clone(), pictures.to_vec());
        let id = SharedString::from(format!("picture:{group}:{at}"));
        opens(id, child, move |window, cx| _ = view.update(cx, |v, cx| v.open_pictures(group.clone(), pictures.clone(), at, window, cx))).child(probe)
    }
}

/// `child` opening a preview on a click; the press doesn't reach the text around it, whose selection would take the keys.
fn opens(id: SharedString, child: impl IntoElement, open: impl Fn(&mut Window, &mut App) + 'static) -> Stateful<Div> {
    div().id(id).relative().cursor_pointer().child(child).on_mouse_down(MouseButton::Left, |_, _, cx| cx.stop_propagation()).on_click(move |_, window, cx| {
        cx.stop_propagation();
        open(window, cx);
    })
}

pub(crate) fn pictures(paths: &[PathBuf]) -> Vec<Picture> {
    paths.iter().map(|p| Picture { alt: String::new(), url: p.to_string_lossy().into_owned() }).collect()
}

/// The file an image in a reply points at: an absolute path, a `file:` URL, or a path under `cwd`; a web address is none.
pub(crate) fn local_image(url: &str, cwd: &Path) -> Option<PathBuf> {
    let url = Url::from_directory_path(cwd).ok()?.join(url).ok()?;
    let path = if url.scheme() == "file" { url.to_file_path().ok()? } else { return None };
    crate::composer::is_image(&path).then_some(path)
}

/// A reply's paragraph holding only images of files, drawn by [`ReplyImages`] so each opens the preview; any other image draws as TextView draws it.
pub(crate) struct ReplyImages {
    pub(crate) cwd: PathBuf,
    pub(crate) group: SharedString,
    pub(crate) view: WeakEntity<View>,
}

/// The pictures of a paragraph holding only images of files, or none.
fn reply_pictures(node: &markdown_ast::Node, cwd: &Path) -> Option<Vec<Picture>> {
    let markdown_ast::Node::Paragraph(p) = node else { return None };
    let mut pictures = Vec::new();
    for child in &p.children {
        match child {
            markdown_ast::Node::Image(i) => pictures.push(Picture { alt: i.alt.clone(), url: local_image(&i.url, cwd)?.to_string_lossy().into_owned() }),
            markdown_ast::Node::Text(t) if t.value.trim().is_empty() => {}
            markdown_ast::Node::Break(_) => {}
            _ => return None,
        }
    }
    (!pictures.is_empty()).then_some(pictures)
}

const REPLY_IMAGE_MAX_H: f32 = 360.;

impl MarkdownPlugin for ReplyImages {
    fn is_block(&self) -> bool {
        true
    }

    fn name(&self) -> &str {
        "reply-images"
    }

    fn parse(&self, node: &markdown_ast::Node, cx: &MarkdownParseContext<'_>) -> Option<MarkdownNode> {
        let pictures = reply_pictures(node, &self.cwd)?;
        Some(MarkdownNode::new("reply-images", pictures).markdown(cx.node_source(node).unwrap_or_default().to_string()))
    }

    fn render(&self, node: &MarkdownNode, _: &mut Window, _: &mut App) -> impl IntoElement {
        let pictures = node.data::<Vec<Picture>>().cloned().unwrap_or_default();
        // Keyed by the paragraph's first image, so two paragraphs of one reply don't share where their pictures were drawn.
        let group = SharedString::from(format!("{}:{}", self.group, pictures.first().map_or("", |p| p.url.as_str())));
        let images = pictures.iter().enumerate().map(|(at, p)| {
            let (view, all, key) = (self.view.clone(), pictures.clone(), (group.clone(), at));
            let image = img(PathBuf::from(&p.url)).max_w(relative(1.)).max_h(px(REPLY_IMAGE_MAX_H)).rounded(px(8.)).object_fit(ObjectFit::Contain);
            // Where the image was drawn, for the preview to grow out of it and shrink back into it.
            let probe = {
                let view = view.clone();
                canvas(
                    |_, _, _| {},
                    move |b, _, _, cx| {
                        if let Some(v) = view.upgrade() {
                            v.read(cx).images.drawn.borrow_mut().insert(key.clone(), b);
                        }
                    },
                )
                .absolute()
                .inset_0()
            };
            let group = group.clone();
            opens(SharedString::from(format!("reply-image:{group}:{at}")), image, move |window, cx| {
                _ = view.update(cx, |v, cx| v.open_pictures(group.clone(), all.clone(), at, window, cx));
            })
            .child(probe)
        });
        div().my(px(4.)).flex().flex_wrap().gap(px(8.)).text_color(TEXT_3).children(images)
    }
}

impl Gallery for View {
    fn lightbox(&mut self) -> &mut Option<Lightbox> {
        &mut self.images.lightbox
    }

    fn image(&self, picture: &Picture, _: &App) -> Loaded {
        let path = PathBuf::from(&picture.url);
        match self.images.sizes.get(&path) {
            Some(Some(size)) => Loaded::Ready(path, *size),
            Some(None) => Loaded::Failed,
            None => Loaded::Waiting,
        }
    }

    fn thumb(&self, group: &SharedString, at: usize) -> Option<Bounds<Pixels>> {
        self.images.drawn.borrow().get(&(group.clone(), at)).copied()
    }

    fn links(&self) -> bool {
        false
    }

    fn open_link(&mut self, _: String, _: &mut Window, _: &mut Context<Self>) {}
}

impl View {
    /// Previews `pictures` from picture `at`, reading the sizes of those not read yet off the UI thread.
    pub(crate) fn open_pictures(&mut self, group: SharedString, pictures: Vec<Picture>, at: usize, window: &mut Window, cx: &mut Context<Self>) {
        let unread: Vec<PathBuf> = pictures.iter().map(|p| PathBuf::from(&p.url)).filter(|p| !self.images.sizes.contains_key(p)).collect();
        self.open_lightbox(group, pictures, at, window, cx);
        if unread.is_empty() {
            return;
        }
        cx.spawn(async move |this, cx| {
            let sizes = cx.background_spawn(async move { sizes_of(unread) }).await;
            this.update(cx, |v, cx| {
                v.images.sizes.extend(sizes);
                cx.notify();
            })
            .ok();
        })
        .detach();
    }
}

#[cfg(test)]
mod tests {
    use super::{local_image, reply_pictures};
    use gpui_kit::base::text::markdown_ast::{Image, Node, Paragraph, Text};
    use std::path::{Path, PathBuf};

    #[test]
    fn a_replys_image_is_a_file_under_the_chats_folder_unless_absolute_and_never_a_web_address() {
        let cwd = Path::new("/r");
        assert_eq!(local_image("shots/a.png", cwd), Some(PathBuf::from("/r/shots/a.png")));
        assert_eq!(local_image("/tmp/b.JPG", cwd), Some(PathBuf::from("/tmp/b.JPG")));
        assert_eq!(local_image("file:///tmp/c.webp", cwd), Some(PathBuf::from("/tmp/c.webp")));
        assert_eq!(local_image("https://x.dev/a.png", cwd), None);
        assert_eq!(local_image("data:image/png;base64,AAAA", cwd), None);
        assert_eq!(local_image("my%20shot.png", cwd), Some(PathBuf::from("/r/my shot.png")));
        assert_eq!(local_image("file:///tmp/a%20b.png", cwd), Some(PathBuf::from("/tmp/a b.png")));
        assert_eq!(local_image("notes.md", cwd), None, "only images open in the preview");
    }

    fn paragraph(children: Vec<Node>) -> Node {
        Node::Paragraph(Paragraph { children, position: None })
    }

    fn image(url: &str) -> Node {
        Node::Image(Image { alt: String::new(), url: url.into(), title: None, position: None })
    }

    fn text(value: &str) -> Node {
        Node::Text(Text { value: value.into(), position: None })
    }

    #[test]
    fn a_paragraph_of_only_file_images_becomes_pictures_and_any_words_or_web_image_keep_it_text() {
        let cwd = Path::new("/r");
        let urls = |n: &Node| reply_pictures(n, cwd).map(|ps| ps.into_iter().map(|p| p.url).collect::<Vec<_>>());
        assert_eq!(urls(&paragraph(vec![image("a.png"), text(" "), image("/b.jpg")])), Some(vec!["/r/a.png".into(), "/b.jpg".into()]));
        assert_eq!(urls(&paragraph(vec![text("see "), image("a.png")])), None);
        assert_eq!(urls(&paragraph(vec![image("a.png"), image("https://x.dev/b.png")])), None);
        assert_eq!(urls(&paragraph(vec![text(" ")])), None);
    }
}
