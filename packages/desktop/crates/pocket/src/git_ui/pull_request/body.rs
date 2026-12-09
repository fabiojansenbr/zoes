use crate::chat::selectable::selectable;
use gpui_kit::prelude::FluentBuilder as _;
use gpui_kit::*;
use theme::*;

const SIZE: f32 = 13.5;
const LINE: f32 = 22.;

/// A block of a PR's Markdown, as much of it as a narrow panel shows.
#[derive(Clone, Debug, PartialEq)]
pub(crate) enum Block {
    Heading(u8, String),
    Para(String),
    Task(bool, String),
    Bullet(String),
    Quote(String),
    Code(String),
    Pictures(Vec<Picture>),
}

/// An image the Markdown shows, as `![alt](url)` or `<img src alt>`.
pub(crate) use crate::lightbox::Picture;

/// Whether `at` in `line` falls inside inline code, between backticks.
fn in_code(line: &str, at: usize) -> bool {
    line[..at].matches('`').count() % 2 == 1
}

/// `line` without its images, and the images in the order written; a linked image counts as the image, and one in inline code stays text.
fn take_pictures(line: &str) -> (String, Vec<Picture>) {
    let (mut rest, mut found) = (line.to_string(), Vec::new());
    let mut from = 0;
    loop {
        let markdown = rest[from..].find("![").map(|i| from + i);
        let html = rest[from..].to_ascii_lowercase().find("<img").map(|i| from + i);
        let Some(at) = markdown.into_iter().chain(html).min() else { break };
        from = at + 2;
        if in_code(&rest, at) {
            continue;
        }
        let image = if markdown == Some(at) { markdown_image(&rest, at) } else { Some(html_image(&rest, at)) };
        let Some((start, stop, picture)) = image else { continue };
        found.extend(picture);
        rest.replace_range(start..stop, "");
        from = start;
    }
    if !found.is_empty() {
        rest = rest.split_whitespace().collect::<Vec<_>>().join(" ");
    }
    (rest.trim().to_string(), found)
}

/// The `![alt](url)` at `at` in `s`, with the link around it if any: where it starts and ends, and the image.
fn markdown_image(s: &str, at: usize) -> Option<(usize, usize, Option<Picture>)> {
    let mid = s[at..].find("](").map(|i| at + i)?;
    let end = s[mid..].find(')').map(|i| mid + i)?;
    let url = s[mid + 2..end].split_whitespace().next().unwrap_or_default().to_string();
    let picture = Picture { alt: s[at + 2..mid].to_string(), url };
    let linked = at > 0 && s[..at].ends_with('[') && s[end + 1..].starts_with("](");
    Some(match s[end + 1..].find(')').filter(|_| linked) {
        Some(close) => (at - 1, end + 1 + close + 1, Some(picture)),
        None => (at, end + 1, Some(picture)),
    })
}

/// The `<img>` tag at `at` in `s`: where it starts and ends, and its image when it has a source.
fn html_image(s: &str, at: usize) -> (usize, usize, Option<Picture>) {
    let end = s[at..].find('>').map_or(s.len(), |i| at + i + 1);
    let tag = &s[at..end];
    (at, end, attribute(tag, "src").map(|url| Picture { alt: attribute(tag, "alt").unwrap_or_default(), url }))
}

/// The value of `name="…"` or `name='…'` in an HTML tag.
fn attribute(tag: &str, name: &str) -> Option<String> {
    let lower = tag.to_ascii_lowercase();
    let mut from = 0;
    while let Some(at) = lower[from..].find(name).map(|i| from + i) {
        from = at + name.len();
        let starts_word = lower[..at].ends_with(char::is_whitespace);
        let value = lower[from..].trim_start().strip_prefix('=').map(str::trim_start).filter(|_| starts_word);
        let Some(quote) = value.and_then(|v| v.chars().next()).filter(|c| matches!(c, '"' | '\'')) else { continue };
        let start = tag.len() - value.unwrap_or_default().len() + 1;
        let len = tag[start..].find(quote)?;
        return Some(tag[start..start + len].to_string());
    }
    None
}

/// Adds `pictures` to the images just before, so images written one after another show as one group.
fn push_pictures(out: &mut Vec<Block>, pictures: Vec<Picture>) {
    if pictures.is_empty() {
        return;
    }
    match out.last_mut() {
        Some(Block::Pictures(last)) => last.extend(pictures),
        _ => out.push(Block::Pictures(pictures)),
    }
}

/// The blocks of `md`, leaving out HTML comments and lines that are only a tag, as templates and bots leave.
pub(crate) fn blocks(md: &str) -> Vec<Block> {
    let mut out: Vec<Block> = Vec::new();
    let (mut comment, mut code): (bool, Option<Vec<&str>>) = (false, None);
    // A paragraph runs on until a blank line.
    let mut joins = false;
    // Images found beside text, shown after the line they were on.
    let mut pending = Vec::new();
    for line in md.lines() {
        push_pictures(&mut out, std::mem::take(&mut pending));
        let t = line.trim();
        let joined = std::mem::replace(&mut joins, false);
        if let Some(lines) = code.as_mut() {
            if t.starts_with("```") {
                out.push(Block::Code(lines.join("\n")));
                code = None;
            } else {
                lines.push(line);
            }
            continue;
        }
        if comment {
            comment = !t.contains("-->");
            continue;
        }
        if t.starts_with("<!--") {
            comment = !t.contains("-->");
            continue;
        }
        if t.starts_with("```") {
            code = Some(Vec::new());
            continue;
        }
        let (rest, pictures) = take_pictures(t);
        let t = rest.as_str();
        pending = pictures;
        if t.is_empty() && !pending.is_empty() {
            push_pictures(&mut out, std::mem::take(&mut pending));
            continue;
        }
        let block = match () {
            _ if t.is_empty() || (t.starts_with('<') && t.ends_with('>')) => None,
            _ if t.starts_with('#') => Some(Block::Heading(t.bytes().take_while(|b| *b == b'#').count().min(6) as u8, plain(t.trim_start_matches('#').trim()))),
            _ => match t.get(..6).map(str::to_ascii_lowercase).as_deref() {
                Some("- [x] " | "* [x] ") => Some(Block::Task(true, plain(&t[6..]))),
                Some("- [ ] " | "* [ ] ") => Some(Block::Task(false, plain(&t[6..]))),
                _ if t.starts_with("- ") || t.starts_with("* ") => Some(Block::Bullet(plain(&t[2..]))),
                _ if t.starts_with('>') => {
                    let said = plain(t.trim_start_matches('>').trim());
                    if let Some(Block::Quote(q)) = out.last_mut() {
                        q.push('\n');
                        q.push_str(&said);
                        continue;
                    }
                    Some(Block::Quote(said))
                }
                _ => {
                    joins = true;
                    if let (Some(Block::Para(p)), true) = (out.last_mut(), joined) {
                        p.push(' ');
                        p.push_str(&plain(t));
                        continue;
                    }
                    Some(Block::Para(plain(t)))
                }
            },
        };
        out.extend(block);
    }
    push_pictures(&mut out, pending);
    if let Some(lines) = code {
        out.push(Block::Code(lines.join("\n")));
    }
    out
}

/// `s` without the inline marks a panel can't style: code ticks, bold, and links reduced to their text.
fn plain(s: &str) -> String {
    let mut out = s.replace("**", "").replace('`', "");
    let mut from = 0;
    while let Some(open) = out[from..].find('[').map(|i| from + i) {
        let Some(mid) = out[open..].find(']').map(|i| open + i) else { break };
        from = mid;
        let Some(close) = out[mid..].strip_prefix("](").and(out[mid..].find(')')).map(|i| mid + i) else { continue };
        out.replace_range(mid..=close, "");
        out.remove(open);
        from = mid - 1;
    }
    out
}

/// `said` as a Markdown quote, ready to answer under.
pub(crate) fn quote(said: &str) -> String {
    let quoted: Vec<String> = said.trim().lines().map(|l| format!("> {l}").trim_end().to_string()).collect();
    format!("{}\n\n", quoted.join("\n"))
}

/// The room above `cur`, as the web's collapsing margins would leave it: a heading sits apart from what came before and close to what follows, list items sit together.
fn space(prev: Option<&Block>, cur: &Block) -> f32 {
    match (prev, cur) {
        (None, _) => 0.,
        (Some(Block::Para(_)), _) => 12.,
        (_, Block::Heading(..)) | (Some(Block::Heading(..)), _) => 4.,
        (Some(Block::Task(..) | Block::Bullet(_)), Block::Task(..) | Block::Bullet(_)) => 0.,
        _ => 8.,
    }
}

pub(crate) fn selectable_text(id: impl Into<ElementId>, text: impl Into<SharedString>) -> impl IntoElement {
    let text = text.into();
    let styled = StyledText::new(text.clone());
    let layout = styled.layout().clone();
    selectable(id, text, layout, styled)
}

fn checkbox(on: bool) -> Div {
    div()
        .size(px(14.))
        .flex_none()
        .flex()
        .items_center()
        .justify_center()
        .rounded(px(4.))
        .bg(if on { TEXT } else { FILL_3 })
        .when(on, |d| d.child(icon("check", 10., ON_TEXT)))
}

/// `md` as the panel's prose.
pub(crate) fn body_view(selection_scope: &str, md: &str, pictures: &mut dyn FnMut(&str, &[Picture]) -> AnyElement) -> Div {
    let blocks = blocks(md);
    let views: Vec<Div> = blocks
        .iter()
        .enumerate()
        .map(|(i, b)| {
            let text = |t: String| selectable_text(SharedString::from(format!("{selection_scope}:{i}")), t);
            let view = match b.clone() {
                Block::Heading(_, t) => div().text_size(px(15.)).line_height(px(20.)).font_weight(FontWeight::SEMIBOLD).text_color(TEXT).child(text(t)),
                Block::Para(t) => div().child(text(t)),
                Block::Task(done, t) => div()
                    .min_h(px(28.))
                    .py(px(3.))
                    .flex()
                    .items_start()
                    .gap(px(9.))
                    .child(checkbox(done).mt(px(4.)))
                    .child(div().flex_1().min_w_0().child(text(t))),
                Block::Bullet(t) => div()
                    .py(px(2.))
                    .flex()
                    .items_start()
                    .child(div().w(px(18.)).h(px(LINE)).flex_none().pl(px(5.)).flex().items_center().child(ui::dot(5., TEXT_3)))
                    .child(div().flex_1().min_w_0().child(text(t))),
                Block::Quote(t) => div().pl(px(10.)).border_l_2().border_color(SEPARATOR_STRONG).text_color(TEXT_2).child(text(t)),
                Block::Pictures(p) => div().child(pictures(&format!("{selection_scope}:{i}"), &p)),
                Block::Code(t) => div()
                    .px(px(12.))
                    .py(px(8.))
                    .rounded(px(10.))
                    .bg(WELL)
                    .border_1()
                    .border_color(SEPARATOR)
                    .font_family(code_font())
                    .text_size(px(12.5))
                    .line_height(px(LINE))
                    .text_color(TEXT)
                    .child(text(t)),
            };
            view.mt(px(space(i.checked_sub(1).map(|k| &blocks[k]), b)))
        })
        .collect();
    div().flex().flex_col().font_family(ui_font()).text_size(px(SIZE)).line_height(px(LINE)).text_color(TEXT_BODY).children(views)
}

#[cfg(test)]
mod tests {
    use super::{Block, Picture, blocks, quote, space};

    fn pic(alt: &str, url: &str) -> Picture {
        Picture { alt: alt.into(), url: url.into() }
    }

    #[test]
    fn images_written_one_after_another_show_as_one_group() {
        let md = "![first](https://github.com/a.png)\n\n<img width=\"300\" alt=\"second\" src=\"https://github.com/b.png\" />\n\nAfter.";
        assert_eq!(
            blocks(md),
            [Block::Pictures(vec![pic("first", "https://github.com/a.png"), pic("second", "https://github.com/b.png")]), Block::Para("After.".into())]
        );
    }

    #[test]
    fn an_image_inside_a_paragraph_shows_after_its_text() {
        assert_eq!(blocks("See ![shot](https://x/s.png) here."), [Block::Para("See here.".into()), Block::Pictures(vec![pic("shot", "https://x/s.png")])]);
    }

    #[test]
    fn a_linked_image_is_the_image_and_its_link_is_dropped() {
        assert_eq!(blocks("[![CI](https://img.shields.io/ci.svg)](https://ci.example)"), [Block::Pictures(vec![pic("CI", "https://img.shields.io/ci.svg")])]);
    }

    #[test]
    fn an_image_tag_is_read_by_its_own_src_not_one_ending_in_src() {
        assert_eq!(blocks("<img data-src='https://x/lazy.png' src='https://x/real.png'>"), [Block::Pictures(vec![pic("", "https://x/real.png")])]);
        assert_eq!(blocks("<img alt=\"no source\">"), []);
    }

    #[test]
    fn images_keep_their_written_order_across_html_and_markdown() {
        assert_eq!(
            blocks("<img src=\"https://x/1.png\"> ![two](https://x/2.png)"),
            [Block::Pictures(vec![pic("", "https://x/1.png"), pic("two", "https://x/2.png")])]
        );
    }

    #[test]
    fn image_syntax_in_inline_code_stays_text() {
        let said = blocks("Write `![alt](url)` or `<img src=\"x\">` to add one.");
        assert!(!said.iter().any(|b| matches!(b, Block::Pictures(_))));
        assert!(matches!(&said[..], [Block::Para(p)] if p.contains("<img src=\"x\">")));
    }

    #[test]
    fn an_image_in_code_stays_code() {
        assert_eq!(blocks("```\n![a](https://x/a.png)\n```"), [Block::Code("![a](https://x/a.png)".into())]);
    }

    #[test]
    fn a_description_reads_as_headings_paragraphs_and_tasks() {
        let md = "## Summary\nA member invites a teammate\nby email.\n\nSecond `para`.\n\n### Testing\n- [x] Accepted once\n- [ ] Expired link\n* plain bullet";
        assert_eq!(
            blocks(md),
            [
                Block::Heading(2, "Summary".into()),
                Block::Para("A member invites a teammate by email.".into()),
                Block::Para("Second para.".into()),
                Block::Heading(3, "Testing".into()),
                Block::Task(true, "Accepted once".into()),
                Block::Task(false, "Expired link".into()),
                Block::Bullet("plain bullet".into()),
            ]
        );
    }

    #[test]
    fn template_comments_and_bare_tags_are_left_out() {
        let md = "<!--\nThank you for contributing!\n-->\n<details>\n<!-- one line -->\nKept **bold** and [a link](https://x.y).\n</details>";
        assert_eq!(blocks(md), [Block::Para("Kept bold and a link.".into())]);
    }

    #[test]
    fn quotes_join_and_code_keeps_its_lines() {
        let md = "> one\n> two\n\n```rust\nfn a() {}\n  b();\n```\n```\nunclosed";
        assert_eq!(blocks(md), [Block::Quote("one\ntwo".into()), Block::Code("fn a() {}\n  b();".into()), Block::Code("unclosed".into())]);
    }

    #[test]
    fn a_bracket_that_is_not_a_link_stays_as_written() {
        assert_eq!(blocks("See [1] and [the docs](https://x.y), or [x]."), [Block::Para("See [1] and the docs, or [x].".into())]);
    }

    #[test]
    fn an_empty_description_has_no_blocks() {
        assert!(blocks("").is_empty());
        assert!(blocks("\n  \n<!-- -->").is_empty());
    }

    #[test]
    fn a_quote_reply_quotes_every_line_then_leaves_room_to_answer() {
        assert_eq!(quote("Does it remember?\n\nOr only the scroll?\n"), "> Does it remember?\n>\n> Or only the scroll?\n\n");
    }

    #[test]
    fn a_heading_sits_apart_from_what_came_before_and_list_items_sit_together() {
        let (h, p, t) = (Block::Heading(2, String::new()), Block::Para(String::new()), Block::Task(false, String::new()));
        assert_eq!([space(None, &h), space(Some(&p), &h), space(Some(&h), &p), space(Some(&p), &t), space(Some(&t), &t)], [0., 12., 4., 12., 0.]);
        assert_eq!(space(Some(&t), &h), 4.);
    }
}
