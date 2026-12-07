# Design rules

Interaction rules every screen follows. Check new UI against them before it ships.

## Popovers and menus

- **A second press on a trigger shuts its popover.** Clicking the button that opened a menu, dropdown or picker closes it; it never closes and reopens.
- **A press outside a popover shuts it**, and a press on another trigger opens that one in the same press.
- **Rows inside a popover act on click** and shut it.

In the desktop app, build the trigger with `ui::popover_trigger(button, open, on_open)` and shut the popover with `on_mouse_down_out`. A plain `on_click` toggle breaks the first rule: the press runs the popover's `on_mouse_down_out` first, which shuts it, and the click that follows reopens it.

## Scroll areas inside a scrolling page

- **An inner list keeps the wheel until it reaches its top or bottom.** Only then does the page around it scroll. Scrolling over the Tasks card or the Machines page's process list never moves the chat or the page while the list still has rows to show.
- **A fling of the page that carries an inner list under the pointer keeps moving the page.** The list takes only a gesture that started over it.

In the desktop app, GPUI's scroll (`overflow_y_scroll`, `uniform_list`, `list`) never stops the wheel event, so without help the page moves together with the list. Wire every nested scroll area with `ui::nested_scroll`:

- the outer area gets `.on_scroll(outer_wheel(&handle, &wheeled))`, with its `ScrollHandle` and a `Wheeled` kept on its state. An outer `list` records the time in its own `set_scroll_handler` instead, and only when the wheel moved it. A wheel at its end must not keep the inner area from the wheel. The chat (`chat/transcript.rs`) still records every wheel, so wheeling at its bottom holds back the Tasks card for half a second;
- the inner one gets `.on_scroll(inner_wheel(&handle, &last, &wheeled))`, where `handle` is the `ScrollHandle` it tracks (a `uniform_list`'s is `scroll.0.borrow().base_handle`) and `last` is a `Wheeled` that lives as long as the inner area does.

See `chat/todos.rs` (inside the chat) and `settings/monitor/procs.rs` (inside Settings).
