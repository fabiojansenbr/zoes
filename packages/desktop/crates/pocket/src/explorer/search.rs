use super::{Explorer, ExplorerEvent, name_of};
use crate::desktop::Desktop;
use crate::desktop::chrome::id;
use ::search::{Batch, FileHits, Query, Regex, Search};
use gpui_kit::component::input::{Input, InputEvent, InputState};
use gpui_kit::component::scroll::ScrollableElement as _;
use gpui_kit::component::tooltip::Tooltip;
use gpui_kit::prelude::FluentBuilder as _;
use gpui_kit::*;
use std::collections::{HashMap, HashSet};
use std::ops::Range;
use std::path::{Path, PathBuf};
use std::time::Duration;
use theme::*;

const DEBOUNCE: Duration = Duration::from_millis(150);
const ROW: f32 = 26.;

/// Where each match to replace is, by file: (line, byte in line).
pub(crate) type Targets = Vec<(PathBuf, HashSet<(usize, usize)>)>;

#[derive(Clone, Copy, Debug, PartialEq)]
pub enum Entry {
    File(usize),
    Hit(usize, usize),
}

#[derive(Default)]
pub struct Results {
    pub files: Vec<FileHits>,
    folded: HashSet<PathBuf>,
    entries: Vec<Entry>,
    pub done: bool,
    pub truncated: bool,
    pub error: Option<String>,
}

impl Results {
    /// Clears what a search found, keeping which files are folded.
    pub fn reset(&mut self) {
        *self = Self { folded: std::mem::take(&mut self.folded), ..Self::default() };
    }

    pub fn add(&mut self, batch: Batch) {
        self.files.extend(batch.files);
        (self.done, self.truncated) = (batch.done, batch.truncated);
        self.lay_out();
    }

    pub fn entries(&self) -> &[Entry] {
        &self.entries
    }

    pub fn count(&self) -> usize {
        self.files.iter().map(|f| f.hits.len()).sum()
    }

    pub fn folded(&self, file: usize) -> bool {
        self.files.get(file).is_some_and(|f| self.folded.contains(&f.path))
    }

    pub fn toggle(&mut self, file: usize) {
        let Some(path) = self.files.get(file).map(|f| f.path.clone()) else { return };
        if !self.folded.remove(&path) {
            self.folded.insert(path);
        }
        self.lay_out();
    }

    pub fn all_folded(&self) -> bool {
        !self.files.is_empty() && self.files.iter().all(|f| self.folded.contains(&f.path))
    }

    /// Folds every file, or opens them all when all are folded.
    pub fn fold_all(&mut self) {
        self.folded = if self.all_folded() { HashSet::new() } else { self.files.iter().map(|f| f.path.clone()).collect() };
        self.lay_out();
    }

    /// Drops a match from the list, or a whole file for `None`.
    pub fn dismiss(&mut self, file: usize, hit: Option<usize>) {
        let Some(f) = self.files.get_mut(file) else { return };
        match hit {
            Some(h) if h < f.hits.len() => {
                f.hits.remove(h);
            }
            Some(_) => return,
            None => f.hits.clear(),
        }
        if f.hits.is_empty() {
            self.files.remove(file);
        }
        self.lay_out();
    }

    /// The matches to replace: one for `Some((file, Some(hit)))`, a file's for `Some((file, None))`, all for `None`.
    pub fn targets(&self, pick: Option<(usize, Option<usize>)>) -> Targets {
        let files = match pick {
            Some((f, _)) => f..f + 1,
            None => 0..self.files.len(),
        };
        let take = |f: &FileHits| match pick {
            Some((_, Some(h))) => f.hits.get(h).into_iter().map(|h| (h.line, h.start)).collect(),
            _ => f.hits.iter().map(|h| (h.line, h.start)).collect(),
        };
        self.files.get(files).unwrap_or_default().iter().map(|f| (f.path.clone(), take(f))).filter(|(_, at): &(_, HashSet<_>)| !at.is_empty()).collect()
    }

    pub fn remove(&mut self, done: &Targets) {
        for (path, at) in done {
            if let Some(f) = self.files.iter_mut().find(|f| &f.path == path) {
                f.hits.retain(|h| !at.contains(&(h.line, h.start)));
            }
        }
        self.files.retain(|f| !f.hits.is_empty());
        self.lay_out();
    }

    fn lay_out(&mut self) {
        self.entries.clear();
        for (i, f) in self.files.iter().enumerate() {
            self.entries.push(Entry::File(i));
            if !self.folded.contains(&f.path) {
                self.entries.extend((0..f.hits.len()).map(|h| Entry::Hit(i, h)));
            }
        }
    }
}

#[derive(Clone, Copy, Default, PartialEq)]
pub struct Opts {
    pub case: bool,
    pub word: bool,
    pub regex: bool,
    pub keep: bool,
}

#[derive(Clone, Copy)]
enum Opt {
    Case,
    Word,
    Regex,
    Keep,
}

#[derive(Clone)]
pub(crate) struct Replacement {
    pub re: Regex,
    pub with: String,
    pub regex: bool,
    pub keep: bool,
    pub at: Targets,
}

pub(crate) struct SearchPage {
    query: Entity<InputState>,
    with: Entity<InputState>,
    include: Entity<InputState>,
    exclude: Entity<InputState>,
    opts: Opts,
    replacing: bool,
    /// A replace still writing; the results' offsets may shift under it, so no other runs till it's done.
    writing: bool,
    results: Results,
    /// The pattern the results were found with, which a replace looks for again.
    searched: Option<Regex>,
    /// Dropping it stops the search.
    run: Option<Task<()>>,
    scroll: UniformListScrollHandle,
    _subs: Vec<Subscription>,
}

fn field(placeholder: &'static str, window: &mut Window, cx: &mut Context<Explorer>) -> Entity<InputState> {
    cx.new(|cx| InputState::new(window, cx).placeholder(placeholder))
}

impl SearchPage {
    fn new(window: &mut Window, cx: &mut Context<Explorer>) -> Self {
        let (query, with) = (field("Search", window, cx), field("Replace", window, cx));
        let (include, exclude) = (field("e.g. *.rs, src", window, cx), field("e.g. *.lock, vendor", window, cx));
        let research = |this: &mut Explorer, _: &Entity<InputState>, ev: &InputEvent, _: &mut Window, cx: &mut Context<Explorer>| {
            if let InputEvent::Change = ev {
                this.start_search(cx);
            }
        };
        let mut subs: Vec<Subscription> = [&query, &include, &exclude].into_iter().map(|f| cx.subscribe_in(f, window, research)).collect();
        subs.push(cx.subscribe_in(&with, window, |_, _, ev: &InputEvent, _, cx| {
            if let InputEvent::Change = ev {
                cx.notify();
            }
        }));
        Self {
            query,
            with,
            include,
            exclude,
            opts: Opts::default(),
            replacing: false,
            writing: false,
            results: Results::default(),
            searched: None,
            run: None,
            scroll: UniformListScrollHandle::new(),
            _subs: subs,
        }
    }

    fn query(&self, cx: &App) -> Query {
        let text = |f: &Entity<InputState>| f.read(cx).value().to_string();
        let Opts { case, word, regex, .. } = self.opts;
        Query { text: text(&self.query), case, word, regex, include: text(&self.include), exclude: text(&self.exclude) }
    }

    /// Replace All waits for the whole search, so it replaces every match rather than those found so far.
    fn can_replace(&self, all: bool) -> bool {
        !self.writing && self.searched.is_some() && (self.results.done || !all)
    }

    fn fail(&mut self, error: String) {
        (self.run, self.searched) = (None, None);
        self.results.reset();
        (self.results.error, self.results.done) = (Some(error), true);
    }
}

impl Explorer {
    pub(crate) fn open_search(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let page = self.search.get_or_insert_with(|| SearchPage::new(window, cx));
        page.query.update(cx, |s, cx| {
            let len = s.value().len();
            s.focus(window, cx);
            s.set_selected_range(0..len, cx);
        });
        self.searching = true;
        cx.notify();
    }

    /// Back to the tree, keeping the search for next time; false when the tree already shows.
    pub(crate) fn close_search(&mut self) -> bool {
        std::mem::replace(&mut self.searching, false)
    }

    pub(crate) fn start_search(&mut self, cx: &mut Context<Self>) {
        let (root, files) = (self.inputs.root.clone().filter(|_| self.inputs.local), self.inputs.files.clone());
        let Some(page) = self.search.as_mut() else { return };
        let query = page.query(cx);
        // The results stay up until the new search's first batch, but what they found may no longer be what the fields say.
        (page.run, page.searched) = (None, None);
        cx.notify();
        let (root, re) = match plan(&query, root) {
            Ok(Some(found)) => found,
            Ok(None) => {
                page.results.reset();
                page.results.done = true;
                return;
            }
            Err(e) => return page.fail(e),
        };
        page.results.done = false;
        page.run = Some(cx.spawn(async move |this, cx| {
            let bg = cx.background_executor().clone();
            bg.timer(DEBOUNCE).await;
            let mut search = match bg.spawn(async move { Search::new(Path::new(&root), &query, move |name| files.shows(name)) }).await {
                Ok(search) => search,
                Err(e) => {
                    this.update(cx, |this, cx| this.landed_search(Err(e), true, &re, cx)).ok();
                    return;
                }
            };
            let mut first = true;
            loop {
                let (batch, back) = bg.spawn(async move { (search.next_batch(), search) }).await;
                search = back;
                let done = batch.done;
                if this.update(cx, |e, cx| e.landed_search(Ok(batch), std::mem::take(&mut first), &re, cx)).is_err() || done {
                    break;
                }
            }
        }));
    }

    /// A search's batch, its first replacing what the last search found so the list never flashes empty.
    fn landed_search(&mut self, batch: Result<Batch, String>, first: bool, re: &Regex, cx: &mut Context<Self>) {
        let Some(page) = self.search.as_mut() else { return };
        if first {
            page.results.reset();
            page.searched = Some(re.clone());
        }
        match batch {
            Ok(batch) => page.results.add(batch),
            Err(e) => return page.fail(e),
        }
        cx.notify();
    }

    fn flip(&mut self, opt: Opt, cx: &mut Context<Self>) {
        let Some(page) = self.search.as_mut() else { return };
        let o = &mut page.opts;
        let on = match opt {
            Opt::Case => &mut o.case,
            Opt::Word => &mut o.word,
            Opt::Regex => &mut o.regex,
            Opt::Keep => &mut o.keep,
        };
        *on = !*on;
        if matches!(opt, Opt::Keep) {
            return cx.notify();
        }
        self.start_search(cx);
    }

    fn replace(&mut self, pick: Option<(usize, Option<usize>)>, cx: &mut Context<Self>) {
        let Some(page) = self.search.as_ref().filter(|p| p.can_replace(pick.is_none())) else { return };
        let Some(re) = page.searched.clone() else { return };
        let at = page.results.targets(pick);
        if at.is_empty() {
            return;
        }
        let with = page.with.read(cx).value().to_string();
        cx.emit(ExplorerEvent::Replace(Replacement { re, with, regex: page.opts.regex, keep: page.opts.keep, at }));
    }

    /// Drops the matches `Desktop` took to replace, before their files are written.
    pub(crate) fn replacing(&mut self, at: &Targets, cx: &mut Context<Self>) {
        if let Some(page) = self.search.as_mut() {
            page.results.remove(at);
            page.writing = true;
            cx.notify();
        }
    }

    pub(crate) fn replaced(&mut self, cx: &mut Context<Self>) {
        if let Some(page) = self.search.as_mut() {
            page.writing = false;
        }
        self.start_search(cx);
    }

    fn open_hit(&self, file: usize, hit: usize, pin: bool, cx: &mut Context<Self>) {
        let Some(f) = self.search.as_ref().and_then(|p| p.results.files.get(file)) else { return };
        let Some(h) = f.hits.get(hit) else { return };
        cx.emit(ExplorerEvent::OpenAt { path: f.path.to_string_lossy().to_string(), line: h.line as u32, column: h.column as u32, pin });
    }

    pub(super) fn render_search(&mut self, cx: &mut Context<Self>) -> Stateful<Div> {
        let Some(page) = self.search.as_ref() else { return div().id("explore-search") };
        let back = ui::icon_button("search-back", "back").tooltip(|window, cx| Tooltip::new("Back to Files").build(window, cx)).on_click(cx.listener(
            |this, _: &ClickEvent, _, cx| {
                this.close_search();
                cx.notify();
            },
        ));
        let head = div()
            .h(px(36.))
            .px(px(6.))
            .flex()
            .flex_none()
            .items_center()
            .gap(px(4.))
            .child(back)
            .child(div().text_size(px(13.)).font_weight(FontWeight::SEMIBOLD).child("Search in files"));
        div()
            .id("explore-search")
            .flex_1()
            .min_h_0()
            .flex()
            .flex_col()
            .child(head)
            .child(self.render_form(page, cx))
            .child(self.render_status(page, cx))
            .child(self.render_results(page, cx))
    }

    fn render_form(&self, page: &SearchPage, cx: &mut Context<Self>) -> Div {
        let o = page.opts;
        let disclose = ui::icon_button_sized("search-replace-toggle", if page.replacing { "chevron-down" } else { "chevron-right" }, 22., TEXT_3)
            .tooltip(|window, cx| Tooltip::new("Toggle Replace").build(window, cx))
            .on_click(cx.listener(|this, _: &ClickEvent, window, cx| {
                let Some(page) = this.search.as_mut() else { return };
                page.replacing = !page.replacing;
                let target = if page.replacing { &page.with } else { &page.query };
                target.update(cx, |s, cx| s.focus(window, cx));
                cx.notify();
            }));
        let query = text_box(&page.query, page.results.error.is_some())
            .child(opt_button("search-case", "Aa", "Match Case", o.case, Opt::Case, cx))
            .child(opt_button("search-word", "ab", "Match Whole Word", o.word, Opt::Word, cx))
            .child(opt_button("search-regex", ".*", "Use Regular Expression", o.regex, Opt::Regex, cx));
        let replace = page.replacing.then(|| {
            let all = ui::icon_button_sized(
                "search-replace-all",
                "replace-all",
                26.,
                if page.can_replace(true) && page.results.count() > 0 { TEXT_2 } else { TEXT_4 },
            )
            .tooltip(|window, cx| Tooltip::new("Replace All").build(window, cx))
            .on_click(cx.listener(|this, _: &ClickEvent, _, cx| this.replace(None, cx)));
            div()
                .flex()
                .items_center()
                .gap(px(4.))
                .child(text_box(&page.with, false).flex_1().child(opt_button("search-keep", "AB", "Preserve Case", o.keep, Opt::Keep, cx)))
                .child(all)
        });
        let globs = |label: &'static str, input: &Entity<InputState>| {
            div().flex().flex_col().gap(px(4.)).child(div().text_size(px(11.5)).text_color(TEXT_3).child(label)).child(text_box(input, false))
        };
        let fields = div()
            .flex_1()
            .min_w_0()
            .flex()
            .flex_col()
            .gap(px(6.))
            .child(query)
            .children(replace)
            .child(globs("files to include", &page.include))
            .child(globs("files to exclude", &page.exclude));
        div().pl(px(4.)).pr(px(10.)).flex().flex_none().items_start().gap(px(2.)).child(div().pt(px(4.)).child(disclose)).child(fields)
    }

    fn render_status(&self, page: &SearchPage, cx: &mut Context<Self>) -> Div {
        let r = &page.results;
        let busy = page.run.is_some() && !r.done;
        let text = match (&r.error, r.count()) {
            (Some(e), _) => e.clone(),
            (None, 0) if busy || page.searched.is_none() => String::new(),
            (None, 0) => "No results".into(),
            (None, n) => {
                let files = r.files.len();
                let more = if r.truncated { "+" } else { "" };
                format!("{n}{more} result{} in {files} file{}", if n == 1 { "" } else { "s" }, if files == 1 { "" } else { "s" })
            }
        };
        let (glyph, tip) = if r.all_folded() { ("unfold", "Expand All") } else { ("fold", "Collapse All") };
        let fold = ui::icon_button_sized("search-fold", glyph, 24., TEXT_3).tooltip(move |window, cx| Tooltip::new(tip).build(window, cx)).on_click(
            cx.listener(|this, _: &ClickEvent, _, cx| {
                if let Some(page) = this.search.as_mut() {
                    page.results.fold_all();
                    cx.notify();
                }
            }),
        );
        let clear = ui::icon_button_sized("search-clear", "x", 24., TEXT_3)
            .tooltip(|window, cx| Tooltip::new("Clear Search Results").build(window, cx))
            .on_click(cx.listener(|this, _: &ClickEvent, window, cx| {
                let Some(page) = this.search.as_ref() else { return };
                page.query.update(cx, |s, cx| {
                    s.set_value("", window, cx);
                    s.focus(window, cx);
                });
                this.start_search(cx);
            }));
        div()
            .h(px(30.))
            .pl(px(14.))
            .pr(px(8.))
            .flex()
            .flex_none()
            .items_center()
            .gap(px(6.))
            .text_size(px(12.))
            .text_color(if r.error.is_some() { FAILED_TEXT } else { TEXT_3 })
            .when(busy, |d| d.child(spinner("search-busy", 12., TEXT_3)))
            .child(div().flex_1().truncate().child(text))
            .when(!r.files.is_empty(), |d| d.child(fold))
            .when(page.searched.is_some(), |d| d.child(clear))
    }

    fn render_results(&self, page: &SearchPage, cx: &mut Context<Self>) -> Stateful<Div> {
        let lines = page.results.entries().len();
        let list = uniform_list(
            "search-results",
            lines,
            cx.processor(|this, range: Range<usize>, _, cx| {
                let Some(page) = this.search.as_ref() else { return Vec::new() };
                let root = this.inputs.root.clone().unwrap_or_default();
                let with = page.replacing.then(|| page.with.read(cx).value().to_string());
                let entries: Vec<Entry> = page.results.entries()[range].to_vec();
                entries
                    .into_iter()
                    .map(|entry| match entry {
                        Entry::File(f) => this.file_row(f, &root, with.is_some(), cx),
                        Entry::Hit(f, h) => this.hit_row(f, h, with.as_deref(), cx),
                    })
                    .collect::<Vec<_>>()
            }),
        )
        .track_scroll(&page.scroll)
        .size_full()
        .px(px(8.))
        .pb(px(8.));
        div().id("search-results").relative().flex_1().min_h_0().child(list).vertical_scrollbar(&page.scroll)
    }

    fn file_row(&self, file: usize, root: &str, replacing: bool, cx: &mut Context<Self>) -> AnyElement {
        let Some(page) = self.search.as_ref() else { return div().into_any_element() };
        let Some(f) = page.results.files.get(file) else { return div().into_any_element() };
        let name = name_of(&f.path);
        let dir = f.path.parent().map(|d| crate::explorer::preview::relative(&d.to_string_lossy(), root)).unwrap_or_default();
        let folded = page.results.folded(file);
        let group = SharedString::from(format!("search-file-{file}"));
        let actions = div()
            .flex()
            .items_center()
            .invisible()
            .group_hover(group.clone(), |s| s.visible())
            .when(replacing, |d| {
                d.child(
                    ui::icon_button_sized(id(format!("search-file-replace-{file}")), "replace-all", 22., TEXT_2)
                        .tooltip(|window, cx| Tooltip::new("Replace All in File").build(window, cx))
                        .on_click(cx.listener(move |this, _: &ClickEvent, _, cx| {
                            cx.stop_propagation();
                            this.replace(Some((file, None)), cx);
                        })),
                )
            })
            .child(
                ui::icon_button_sized(id(format!("search-file-dismiss-{file}")), "x", 22., TEXT_2)
                    .tooltip(|window, cx| Tooltip::new("Dismiss").build(window, cx))
                    .on_click(cx.listener(move |this, _: &ClickEvent, _, cx| {
                        cx.stop_propagation();
                        if let Some(page) = this.search.as_mut() {
                            page.results.dismiss(file, None);
                            cx.notify();
                        }
                    })),
            );
        div()
            .id(id(format!("search-file-{}", f.path.display())))
            .group(group)
            .w_full()
            .h(px(ROW))
            .pl(px(4.))
            .pr(px(6.))
            .flex()
            .flex_none()
            .items_center()
            .gap(px(6.))
            .rounded(px(7.))
            .cursor_pointer()
            .text_size(px(13.))
            .hover(|s| s.bg(FILL_2))
            .child(icon(if folded { "chevron-right" } else { "chevron-down" }, 12., TEXT_4))
            .child(file_icon(&name, false, false, 16.))
            .child(div().flex_none().font_weight(FontWeight(500.)).child(name))
            .child(div().flex_1().min_w_0().truncate().text_size(px(12.)).text_color(TEXT_3).child(dir))
            .child(actions)
            .child(div().px(px(6.)).rounded(px(8.)).bg(FILL_2).text_size(px(11.)).text_color(TEXT_2).child(f.hits.len().to_string()))
            .on_click(cx.listener(move |this, _: &ClickEvent, _, cx| {
                if let Some(page) = this.search.as_mut() {
                    page.results.toggle(file);
                    cx.notify();
                }
            }))
            .into_any_element()
    }

    fn hit_row(&self, file: usize, hit: usize, with: Option<&str>, cx: &mut Context<Self>) -> AnyElement {
        let Some(page) = self.search.as_ref() else { return div().into_any_element() };
        let Some(h) = page.results.files.get(file).and_then(|f| f.hits.get(hit)) else { return div().into_any_element() };
        let new =
            with.zip(page.searched.as_ref()).map(|(w, re)| ::search::replacement_for(re, &h.snippet, h.range.clone(), w, page.opts.regex, page.opts.keep));
        let group = SharedString::from(format!("search-hit-{file}-{hit}"));
        let actions = div()
            .flex()
            .items_center()
            .invisible()
            .group_hover(group.clone(), |s| s.visible())
            .when(with.is_some(), |d| {
                d.child(
                    ui::icon_button_sized(id(format!("search-hit-replace-{file}-{hit}")), "replace", 22., TEXT_2)
                        .tooltip(|window, cx| Tooltip::new("Replace").build(window, cx))
                        .on_click(cx.listener(move |this, _: &ClickEvent, _, cx| {
                            cx.stop_propagation();
                            this.replace(Some((file, Some(hit))), cx);
                        })),
                )
            })
            .child(
                ui::icon_button_sized(id(format!("search-hit-dismiss-{file}-{hit}")), "x", 22., TEXT_2)
                    .tooltip(|window, cx| Tooltip::new("Dismiss").build(window, cx))
                    .on_click(cx.listener(move |this, _: &ClickEvent, _, cx| {
                        cx.stop_propagation();
                        if let Some(page) = this.search.as_mut() {
                            page.results.dismiss(file, Some(hit));
                            cx.notify();
                        }
                    })),
            );
        div()
            .id(id(format!("search-hit-{file}-{hit}")))
            .group(group)
            .w_full()
            .h(px(ROW))
            .pl(px(36.))
            .pr(px(6.))
            .flex()
            .flex_none()
            .items_center()
            .gap(px(6.))
            .rounded(px(7.))
            .cursor_pointer()
            .text_size(px(12.5))
            .hover(|s| s.bg(FILL_2))
            .child(div().flex_1().min_w_0().overflow_hidden().whitespace_nowrap().text_color(TEXT_2).child(snippet(
                &h.snippet,
                h.range.clone(),
                new.as_deref(),
            )))
            .child(actions)
            .child(div().flex_none().font_family(MONO).text_size(px(11.)).text_color(TEXT_4).child((h.line + 1).to_string()))
            .on_click(cx.listener(move |this, ev: &ClickEvent, _, cx| this.open_hit(file, hit, ev.click_count() > 1, cx)))
            .into_any_element()
    }
}

/// Where to search and with what pattern: `None` while the query is empty.
fn plan(query: &Query, root: Option<String>) -> Result<Option<(String, Regex)>, String> {
    if query.text.is_empty() {
        return Ok(None);
    }
    let root = root.ok_or(concat!("Search reads folders on ", channel::this_machine!(lower), " only"))?;
    Ok(Some((root, query.matcher()?)))
}

/// Splits off the files with unsaved edits, which a save would write over a replacement.
fn split_drafted(at: Targets, drafts: &HashMap<String, SharedString>) -> (Targets, Targets) {
    at.into_iter().partition(|(path, _)| drafts.contains_key(path.to_string_lossy().as_ref()))
}

/// The line around a match, the match marked; while replacing, struck through and followed by what replaces it.
fn snippet(text: &str, at: Range<usize>, with: Option<&str>) -> StyledText {
    let found = HighlightStyle { color: Some(TEXT.into()), background_color: Some(ACCENT_BG.into()), ..Default::default() };
    let Some(with) = with else { return StyledText::new(text.to_string()).with_highlights([(at, found)]) };
    let gone = HighlightStyle {
        color: Some(DIFF_DEL_TEXT.into()),
        background_color: Some(DIFF_DEL_WORD.into()),
        strikethrough: Some(StrikethroughStyle { thickness: px(1.), color: Some(DIFF_DEL_TEXT.into()) }),
        ..Default::default()
    };
    let added = HighlightStyle { color: Some(DIFF_ADD_TEXT.into()), background_color: Some(DIFF_ADD_BG.into()), ..Default::default() };
    let line = format!("{}{with}{}", &text[..at.end], &text[at.end..]);
    let new = at.end..at.end + with.len();
    StyledText::new(line).with_highlights([(at, gone), (new, added)])
}

fn text_box(input: &Entity<InputState>, bad: bool) -> Div {
    div()
        .h(px(28.))
        .pl(px(8.))
        .pr(px(3.))
        .flex()
        .items_center()
        .gap(px(1.))
        .rounded(px(7.))
        .bg(FILL_2)
        .border_1()
        .border_color(if bad { FAILED.into() } else { gpui_kit::transparent_black() })
        .child(div().flex_1().min_w_0().child(Input::new(input).appearance(false).p_0().text_size(px(12.5))))
}

fn opt_button(name: &'static str, label: &'static str, tip: &'static str, on: bool, opt: Opt, cx: &mut Context<Explorer>) -> Stateful<Div> {
    div()
        .id(name)
        .h(px(22.))
        .min_w(px(22.))
        .px(px(3.))
        .flex()
        .flex_none()
        .items_center()
        .justify_center()
        .rounded(px(5.))
        .cursor_pointer()
        .font_family(MONO)
        .text_size(px(11.))
        .font_weight(FontWeight::SEMIBOLD)
        .text_color(if on { ACCENT } else { TEXT_3 })
        .when(on, |d| d.bg(ACCENT_BG))
        .when(!on, |d| d.hover(|s| s.bg(FILL_3)))
        .tooltip(move |window, cx| Tooltip::new(tip).build(window, cx))
        .on_click(cx.listener(move |this, _: &ClickEvent, _, cx| this.flip(opt, cx)))
        .child(label)
}

impl Desktop {
    pub(crate) fn search_in_files(&mut self, _: &crate::actions::SearchInFiles, window: &mut Window, cx: &mut Context<Self>) {
        self.side = crate::desktop::chrome::Side::Explorer;
        self.sidebar.update(cx, |s, cx| s.set_panel_open(true, cx));
        self.sync_explorer(cx);
        self.explorer.update(cx, |e, cx| e.open_search(window, cx));
        cx.notify();
    }

    pub(crate) fn open_at(&mut self, path: String, (line, column): (u32, u32), pin: bool, cx: &mut Context<Self>) {
        self.open_file(path.clone(), pin, cx);
        self.preview.update(cx, |p, _| p.state.go_to(path, line, column));
    }

    /// Writes a replacement in the background, leaving out files with unsaved edits, which a save would write over.
    pub(crate) fn replace_in_files(&mut self, mut r: Replacement, cx: &mut Context<Self>) {
        let (kept, at) = split_drafted(r.at, &self.preview.read(cx).state.drafts);
        if let Some((path, _)) = kept.first() {
            self.fail(format!("Save “{}” before replacing in it", name_of(path)), cx);
        }
        self.explorer.update(cx, |e, cx| e.replacing(&at, cx));
        r.at = at;
        cx.spawn(async move |this, cx| {
            let paths: Vec<PathBuf> = r.at.iter().map(|(p, _)| p.clone()).collect();
            let failed = cx
                .background_executor()
                .spawn(async move {
                    r.at.iter()
                        .filter_map(|(path, at)| {
                            ::search::replace_file(path, &r.re, at, &r.with, r.regex, r.keep)
                                .err()
                                .map(|e| format!("Couldn’t replace in “{}”: {e}", name_of(path)))
                        })
                        .collect::<Vec<_>>()
                })
                .await;
            this.update(cx, |d, cx| {
                for message in failed {
                    d.fail(message, cx);
                }
                let shown = d.preview.read(cx).state.panes_showing(&paths);
                for pane in shown {
                    d.load_file(pane, cx);
                }
                d.explorer.update(cx, |e, cx| e.replaced(cx));
                cx.notify();
            })
            .ok();
        })
        .detach();
    }
}

#[cfg(test)]
mod tests {
    use super::{Entry, Results, plan, split_drafted};
    use ::search::{Batch, FileHits, Hit, Query};
    use std::collections::{HashMap, HashSet};
    use std::path::PathBuf;

    fn file(path: &str, lines: &[usize]) -> FileHits {
        let hits = lines.iter().map(|&line| Hit { line, start: 0, column: 0, snippet: "a".into(), range: 0..1 }).collect();
        FileHits { path: PathBuf::from(path), hits }
    }

    fn results(files: Vec<FileHits>) -> Results {
        let mut r = Results::default();
        r.add(Batch { files, done: true, truncated: false });
        r
    }

    #[test]
    fn results_list_each_file_then_its_matches_and_a_folded_file_hides_them() {
        let mut r = results(vec![file("/r/a", &[0, 3]), file("/r/b", &[1])]);
        assert_eq!(r.entries(), [Entry::File(0), Entry::Hit(0, 0), Entry::Hit(0, 1), Entry::File(1), Entry::Hit(1, 0)]);
        r.toggle(0);
        assert_eq!(r.entries(), [Entry::File(0), Entry::File(1), Entry::Hit(1, 0)]);
        assert_eq!(r.count(), 3);
    }

    #[test]
    fn collapse_all_folds_every_file_then_opens_them_all() {
        let mut r = results(vec![file("/r/a", &[0]), file("/r/b", &[1])]);
        r.toggle(1);
        r.fold_all();
        assert_eq!(r.entries(), [Entry::File(0), Entry::File(1)]);
        r.fold_all();
        assert_eq!(r.entries().len(), 4);
    }

    #[test]
    fn a_new_search_keeps_which_files_are_folded() {
        let mut r = results(vec![file("/r/a", &[0])]);
        r.toggle(0);
        r.reset();
        r.add(Batch { files: vec![file("/r/a", &[2])], done: true, truncated: false });
        assert_eq!(r.entries(), [Entry::File(0)]);
    }

    #[test]
    fn dismissing_a_files_last_match_drops_the_file() {
        let mut r = results(vec![file("/r/a", &[0]), file("/r/b", &[1, 2])]);
        r.dismiss(1, Some(0));
        r.dismiss(0, Some(0));
        assert_eq!(r.files, [file("/r/b", &[2])]);
        r.dismiss(0, None);
        assert!(r.entries().is_empty());
    }

    #[test]
    fn a_replace_targets_one_match_a_file_or_everything_and_the_replaced_leave_the_list() {
        let r = results(vec![file("/r/a", &[0, 3]), file("/r/b", &[1])]);
        let at = |lines: &[usize]| lines.iter().map(|&l| (l, 0)).collect::<HashSet<_>>();
        assert_eq!(r.targets(Some((0, Some(1)))), [(PathBuf::from("/r/a"), at(&[3]))]);
        assert_eq!(r.targets(Some((1, None))), [(PathBuf::from("/r/b"), at(&[1]))]);
        assert_eq!(r.targets(Some((5, None))), []);
        let all = r.targets(None);
        assert_eq!(all.len(), 2);
        let mut r = r;
        r.remove(&vec![(PathBuf::from("/r/a"), at(&[0, 3]))]);
        assert_eq!(r.entries(), [Entry::File(0), Entry::Hit(0, 0)]);
    }

    #[test]
    fn an_empty_query_searches_nothing_and_a_folder_on_a_host_or_a_bad_pattern_says_why() {
        let q = |text: &str, regex: bool| Query { text: text.into(), regex, ..Query::default() };
        assert!(plan(&q("", false), Some("/r".into())).unwrap().is_none());
        assert_eq!(plan(&q("a", false), None).unwrap_err(), concat!("Search reads folders on ", channel::this_machine!(lower), " only"));
        assert_eq!(plan(&q("(", true), Some("/r".into())).unwrap_err(), "error: unclosed group");
        assert_eq!(plan(&q("a", false), Some("/r".into())).unwrap().map(|(root, _)| root).as_deref(), Some("/r"));
    }

    #[test]
    fn a_file_with_unsaved_edits_is_left_out_of_a_replace() {
        let at = |p: &str| (PathBuf::from(p), HashSet::from([(0, 0)]));
        let drafts = HashMap::from([("/r/a".to_string(), "draft".into())]);
        let (kept, taken) = split_drafted(vec![at("/r/a"), at("/r/b")], &drafts);
        assert_eq!((kept, taken), (vec![at("/r/a")], vec![at("/r/b")]));
    }
}
