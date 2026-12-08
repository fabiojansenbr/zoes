use super::Changes;
use super::compare::{Choice, switch_label};
use crate::modals::new_session::picker::{menu_input, pick_head};
use gpui_kit::prelude::FluentBuilder as _;
use gpui_kit::*;
use store::scope::Against;
use store::scope::Scope;
use theme::*;

impl Changes {
    /// The switch between Uncommitted and a Compare, with a Compare's line totals.
    pub(super) fn scope_bar(&self, scope: &Scope, against: Option<&str>, cx: &mut Context<Self>) -> Div {
        let cwd = self.inputs.cwd.clone().unwrap_or_default();
        let read = against.and_then(|a| self.view.get(&cwd, a)).and_then(|s| s.files.as_ref());
        let label = switch_label(scope, against);
        let open = self.compare_menu;
        let switch = ui::popover_trigger(
            div()
                .id("changes-scope")
                .h(px(26.))
                .min_w_0()
                .mx(px(9.))
                .px(px(6.))
                .flex()
                .items_center()
                .gap(px(5.))
                .rounded(px(6.))
                .cursor_pointer()
                .text_size(px(12.5))
                .text_color(TEXT_2)
                .when(open, |d| d.bg(FILL_3))
                .hover(|st| st.bg(FILL_2))
                .child(div().min_w_0().truncate().child(label))
                .child(icon("chevron-down", 12., TEXT_2)),
            open,
            cx.listener(|this, _: &MouseDownEvent, window, cx| this.toggle_compare_menu(window, cx)),
        );
        let totals = read.filter(|files| !files.is_empty()).map(|files| {
            let (added, removed) = git::totals(files);
            ui::meta_diff(added, removed, 11.)
        });
        div()
            .h(px(26.))
            .flex_none()
            .pr(px(14.))
            .flex()
            .items_center()
            .gap(px(8.))
            .child(
                div()
                    .relative()
                    .flex_1()
                    .min_w_0()
                    .flex()
                    .child(switch)
                    .when(open, |d| d.child(ui::dropdown(28., ui::menu_in("compare-menu-in", self.scope_menu(scope, cx))))),
            )
            .children(totals)
    }

    /// Uncommitted, and the branches and chat turns to compare against found by the search.
    fn scope_menu(&self, scope: &Scope, cx: &mut Context<Self>) -> Stateful<Div> {
        let choices = self.compare_choices(cx);
        let turns = self.turn_choices(cx);
        let mut rows = Vec::new();
        if !choices.is_empty() {
            rows.push(pick_head("Branches").into_any_element());
        }
        for (n, choice) in choices.into_iter().enumerate() {
            let (label, meta) = match &choice {
                Choice::Base(b) => (b.clone(), Some("base".to_string())),
                Choice::Branch(b) => (b.clone(), None),
            };
            let chosen = scope.compare && choice.against() == scope.against;
            let row =
                ui::pick_row(("compare-ref", n), chosen, Some(icon("branch", 13., TEXT_3)), div().font_family(MONO).text_size(px(12.5)).child(label), meta)
                    .on_click(cx.listener(move |this, _: &ClickEvent, _, cx| this.pick_compare(choice.against(), cx)));
            rows.push(row.into_any_element());
        }
        if !turns.is_empty() {
            rows.push(pick_head("Chat turns").into_any_element());
        }
        for (n, turn) in turns.into_iter().enumerate() {
            let against = turn.against();
            let chosen = scope.compare && matches!(&scope.against, Against::Turn { range, .. } if *range == turn.range);
            let meta = match turn.files {
                0 => "no files".to_string(),
                1 => "1 file".to_string(),
                n => format!("{n} files"),
            };
            let row = ui::pick_row(
                ("compare-turn", n),
                chosen,
                Some(icon("conversation", 13., TEXT_3)),
                div().truncate().text_size(px(12.5)).child(turn.label),
                Some(meta),
            )
            .on_click(cx.listener(move |this, _: &ClickEvent, _, cx| this.pick_compare(against.clone(), cx)));
            rows.push(row.into_any_element());
        }
        let uncommitted = ui::menu_pick("compare-uncommitted", icon("list-flat", 13., TEXT_3), "Uncommitted", !scope.compare).on_click(cx.listener(
            |this, _: &ClickEvent, _, cx| {
                this.compare_menu = false;
                this.change_scope(|s| s.compare = false, cx);
            },
        ));
        ui::pop(div().id("compare-menu"))
            .w(px(320.))
            .flex()
            .flex_col()
            .overflow_hidden()
            .occlude()
            .on_mouse_down_out(cx.listener(|this, _: &MouseDownEvent, _, cx| {
                this.compare_menu = false;
                cx.notify();
            }))
            .child(div().p(px(5.)).child(uncommitted))
            .child(menu_input("search", &self.search))
            .child(div().id("compare-refs").max_h(px(280.)).overflow_y_scroll().p(px(5.)).flex().flex_col().children(rows))
    }
}
