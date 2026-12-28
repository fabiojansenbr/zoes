use super::markdown::{Open, Press, Target, target};
use crate::util::basename;
use gpui_kit::base::text::{MarkdownNode, MarkdownParseContext, MarkdownPlugin, markdown_ast};
use gpui_kit::*;
use std::path::Path;
use theme::*;

/// A file a reply sends: its link as written, its name, and its type and folder.
#[derive(Clone, Debug, PartialEq)]
struct Sent {
    link: String,
    name: String,
    about: String,
}

/// The file a link names, in a chat at work in `cwd`; none for a web address, a session or a folder.
fn file(link: &str, cwd: &str) -> Option<Sent> {
    let Target::File(key) = target(link, cwd, "") else { return None };
    let path = hosts::split(&key).1;
    if path.ends_with(['/', '\\']) {
        return None;
    }
    let name = basename(path);
    let folder = path[..path.len() - name.len()].trim_end_matches(['/', '\\']);
    let kind = Path::new(&name).extension().map(|e| e.to_string_lossy().to_uppercase()).unwrap_or_default();
    let about = [kind.as_str(), folder].into_iter().filter(|part| !part.is_empty()).collect::<Vec<_>>().join(" · ");
    Some(Sent { link: link.to_string(), name, about })
}

/// The files of a paragraph that holds only links to files and stands on its own; none for a link amid text, or one in
/// a list or a quote, which starts past the first column.
fn sent(node: &markdown_ast::Node, cwd: &str) -> Option<Vec<Sent>> {
    let markdown_ast::Node::Paragraph(p) = node else { return None };
    if p.position.as_ref().is_some_and(|at| at.start.column > 1) {
        return None;
    }
    let mut files = Vec::new();
    for child in &p.children {
        match child {
            markdown_ast::Node::Link(l) => files.push(file(&l.url, cwd)?),
            markdown_ast::Node::Text(t) if t.value.trim().is_empty() => {}
            markdown_ast::Node::Break(_) => {}
            _ => return None,
        }
    }
    (!files.is_empty()).then_some(files)
}

/// A reply's paragraph of file links, each drawn as a card led by its type's icon; a click opens it as its link would.
pub(crate) struct FileCards {
    pub(crate) cwd: String,
    pub(crate) open: Open,
}

impl MarkdownPlugin for FileCards {
    fn is_block(&self) -> bool {
        true
    }

    fn name(&self) -> &str {
        "file-cards"
    }

    fn parse(&self, node: &markdown_ast::Node, cx: &MarkdownParseContext<'_>) -> Option<MarkdownNode> {
        let files = sent(node, &self.cwd)?;
        Some(MarkdownNode::new("file-cards", files).markdown(cx.node_source(node).unwrap_or_default().to_string()))
    }

    fn render(&self, node: &MarkdownNode, _: &mut Window, _: &mut App) -> impl IntoElement {
        let files = node.data::<Vec<Sent>>().cloned().unwrap_or_default();
        div().my(px(4.)).flex().flex_wrap().gap(px(8.)).children(files.into_iter().map(|file| card(file, self.open.clone())))
    }
}

fn card(file: Sent, open: Open) -> Stateful<Div> {
    let (follow, menu) = (open.clone(), open);
    let (link, at) = (file.link.clone(), file.link.clone());
    let about = (!file.about.is_empty()).then(|| div().truncate().text_size(px(12.)).line_height(px(16.)).text_color(TEXT_3).child(file.about));
    div()
        .id(SharedString::from(format!("file-card:{}", file.link)))
        .max_w(px(360.))
        .min_w_0()
        .flex()
        .items_center()
        .gap(px(10.))
        .pl(px(10.))
        .pr(px(14.))
        .py(px(8.))
        .rounded(px(10.))
        .border_1()
        .border_color(SEPARATOR)
        .bg(FILL_4)
        .cursor_pointer()
        .hover(|s| s.bg(FILL_3))
        .child(file_icon(&file.name, false, false, 28.))
        .child(
            div()
                .min_w_0()
                .flex()
                .flex_col()
                .child(div().truncate().text_size(px(13.5)).line_height(px(18.)).font_weight(FontWeight::MEDIUM).text_color(TEXT).child(file.name))
                .children(about),
        )
        // The press doesn't reach the text around it, whose selection would take the keys.
        .on_mouse_down(MouseButton::Left, |_, _, cx| cx.stop_propagation())
        .on_mouse_down(MouseButton::Right, move |_, window, cx| {
            cx.stop_propagation();
            menu(&at, Press::Menu, window, cx);
        })
        .on_click(move |_, window, cx| {
            cx.stop_propagation();
            follow(&link, Press::Follow, window, cx);
        })
}

#[cfg(test)]
mod tests {
    use super::{Sent, file, sent};
    use gpui_kit::base::text::markdown_ast::{Link, Node, Paragraph, Text};

    fn link(url: &str) -> Node {
        Node::Link(Link { children: vec![], position: None, url: url.into(), title: None })
    }

    fn text(value: &str) -> Node {
        Node::Text(Text { value: value.into(), position: None })
    }

    fn paragraph(children: Vec<Node>) -> Node {
        Node::Paragraph(Paragraph { children, position: None })
    }

    #[test]
    fn a_card_names_the_file_with_its_type_and_folder() {
        let card = |link, cwd| file(link, cwd).map(|f| (f.name, f.about));
        assert_eq!(card("/home/dev/out/Q3%20report.pdf", "//devbox/home/dev/app"), Some(("Q3 report.pdf".into(), "PDF · /home/dev/out".into())));
        assert_eq!(card("out/data.tar.gz", "/r"), Some(("data.tar.gz".into(), "GZ · /r/out".into())));
        assert_eq!(card("/Makefile", "/r"), Some(("Makefile".into(), String::new())));
        assert_eq!(card("https://x.dev/report.pdf", "/r"), None);
        assert_eq!(card("/home/dev/out/", "/r"), None);
    }

    #[test]
    fn only_a_paragraph_of_nothing_but_file_links_draws_cards() {
        let names = |n: &Node| sent(n, "/r").map(|files| files.into_iter().map(|f| f.name).collect::<Vec<_>>());
        assert_eq!(names(&paragraph(vec![link("/out/a.pdf")])), Some(vec!["a.pdf".into()]));
        assert_eq!(names(&paragraph(vec![link("/out/a.pdf"), text("\n"), link("b.zip")])), Some(vec!["a.pdf".into(), "b.zip".into()]));
        assert_eq!(names(&paragraph(vec![text("See "), link("/out/a.pdf")])), None);
        assert_eq!(names(&paragraph(vec![link("/out/a.pdf"), link("https://x.dev")])), None);
        assert_eq!(names(&paragraph(vec![])), None);
    }

    #[test]
    fn a_card_keeps_the_link_as_written_for_the_click() {
        assert_eq!(file("out/a.pdf:3", "/r").map(|f: Sent| f.link), Some("out/a.pdf:3".into()));
    }
}
