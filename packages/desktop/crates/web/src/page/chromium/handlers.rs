//! CEF's callbacks for a page: its pictures, title, address, loads, cursor, the windows and links it opens, and the
//! messages its script posts. All run on the main thread, inside [`super::pump`].

use super::super::opens_here;
use super::Shared;
use super::engine::IPC;
use crate::{Cursor, Event};
use cef::*;
use std::os::raw::c_int;
use std::rc::Rc;

pub(super) fn client(shared: Rc<Shared>) -> Client {
    Handlers::new(Paint::new(shared.clone()), Display::new(shared.clone()), Loads::new(shared.clone()), Opens::new(shared.clone()), Links::new(shared))
}

fn url_of(browser: Option<&mut Browser>) -> String {
    browser.and_then(|b| b.main_frame()).map(|f| CefString::from(&f.url()).to_string()).unwrap_or_default()
}

wrap_client! {
    struct Handlers {
        paint: RenderHandler,
        display: DisplayHandler,
        loads: LoadHandler,
        opens: LifeSpanHandler,
        links: RequestHandler,
    }

    impl Client {
        fn render_handler(&self) -> Option<RenderHandler> {
            Some(self.paint.clone())
        }

        fn display_handler(&self) -> Option<DisplayHandler> {
            Some(self.display.clone())
        }

        fn load_handler(&self) -> Option<LoadHandler> {
            Some(self.loads.clone())
        }

        fn life_span_handler(&self) -> Option<LifeSpanHandler> {
            Some(self.opens.clone())
        }

        fn request_handler(&self) -> Option<RequestHandler> {
            Some(self.links.clone())
        }
    }
}

wrap_render_handler! {
    struct Paint {
        shared: Rc<Shared>,
    }

    impl RenderHandler {
        fn view_rect(&self, _browser: Option<&mut Browser>, rect: Option<&mut Rect>) {
            if let Some(rect) = rect {
                let (w, h) = self.shared.size.get();
                (rect.x, rect.y, rect.width, rect.height) = (0, 0, w.round() as _, h.round() as _);
            }
        }

        fn screen_info(&self, _browser: Option<&mut Browser>, screen_info: Option<&mut ScreenInfo>) -> c_int {
            let Some(info) = screen_info else { return 0 };
            info.device_scale_factor = self.shared.scale.get();
            1
        }

        fn on_popup_show(&self, browser: Option<&mut Browser>, show: c_int) {
            if show != 0 {
                // The page's picture is kept only while a popup is open; ask for it again to draw the popup over.
                if let Some(host) = browser.and_then(|b| b.host()) {
                    host.invalidate(PaintElementType::VIEW);
                }
                return;
            }
            self.shared.popup_at.set(None);
            self.shared.popup.take();
            if self.shared.popup_texture.take().is_some() {
                (self.shared.sink)(Event::Painted);
            }
            if let Some(view) = self.shared.view.take() {
                self.shared.show(view);
            }
        }

        fn on_popup_size(&self, _browser: Option<&mut Browser>, rect: Option<&Rect>) {
            self.shared.popup_at.set(rect.map(|r| (r.x, r.y)));
        }

        fn on_accelerated_paint(&self, _browser: Option<&mut Browser>, type_: PaintElementType, _dirty_rects: Option<&[Rect]>, info: Option<&AcceleratedPaintInfo>) {
            let shared = &self.shared;
            let (Some(info), Some((device, queue))) = (info, shared.gpu.borrow().clone()) else { return };
            // SAFETY: called inside CEF's callback for this frame, which keeps the DMA-BUF valid until it returns; the
            // device is the app's, and the import waits for its copy to finish.
            match unsafe { osr_texture_import::SharedTextureHandle::new(info).import_texture(&device, &queue) } {
                Ok(texture) => shared.show_texture(type_ == PaintElementType::POPUP, super::Texture { texture, device }),
                Err(e) => {
                    eprintln!("chromium: a frame didn't reach the app's GPU ({e}); pages draw through memory from now on");
                    super::engine::NO_TEXTURES.set(true);
                    shared.failed.set(true);
                    (shared.sink)(Event::Painted);
                }
            }
        }

        fn on_paint(
            &self,
            browser: Option<&mut Browser>,
            type_: PaintElementType,
            _dirty_rects: Option<&[Rect]>,
            buffer: *const u8,
            width: c_int,
            height: c_int,
        ) {
            if buffer.is_null() || width <= 0 || height <= 0 {
                return;
            }
            let len = width as usize * height as usize * 4;
            // SAFETY: CEF keeps `buffer`, width × height BGRA pixels, valid for this call.
            let bgra = unsafe { std::slice::from_raw_parts(buffer, len) }.to_vec();
            let frame = crate::Frame { width: width as u32, height: height as u32, bgra };
            let shared = &self.shared;
            if type_ == PaintElementType::POPUP {
                *shared.popup.borrow_mut() = Some(frame);
                if shared.view.borrow().is_some() {
                    shared.show_with_popup();
                } else if let Some(host) = browser.and_then(|b| b.host()) {
                    host.invalidate(PaintElementType::VIEW);
                }
            } else if shared.popup_at.get().is_some() {
                *shared.view.borrow_mut() = Some(frame);
                shared.show_with_popup();
            } else {
                shared.view.take();
                shared.show(frame);
            }
        }
    }
}

wrap_display_handler! {
    struct Display {
        shared: Rc<Shared>,
    }

    impl DisplayHandler {
        fn on_title_change(&self, _browser: Option<&mut Browser>, title: Option<&CefString>) {
            (self.shared.sink)(Event::Title(title.map(|t| t.to_string()).unwrap_or_default()));
        }

        /// Fires for loads and for the page moving its own history (`pushState`, `#hash`), which wry reports as `Moved`.
        fn on_address_change(&self, _browser: Option<&mut Browser>, frame: Option<&mut Frame>, _url: Option<&CefString>) {
            if frame.is_some_and(|f| f.is_main() != 0) {
                (self.shared.sink)(Event::Moved);
            }
        }

        fn on_cursor_change(&self, _browser: Option<&mut Browser>, _cursor: ::std::os::raw::c_ulong, type_: CursorType, _custom_cursor_info: Option<&CursorInfo>) -> c_int {
            let cursor = cursor_of(type_);
            if self.shared.cursor.replace(cursor) != cursor {
                // Nothing else redraws the app for a pointer that changed over a still page.
                (self.shared.sink)(Event::Painted);
            }
            1
        }

        fn on_console_message(&self, _browser: Option<&mut Browser>, _level: LogSeverity, message: Option<&CefString>, _source: Option<&CefString>, _line: c_int) -> c_int {
            let Some(message) = message.map(|m| m.to_string()) else { return 0 };
            let Some(body) = message.strip_prefix(IPC) else { return 0 };
            (self.shared.sink)(crate::pick::event(body).unwrap_or_else(|| Event::Posted(body.to_string())));
            1
        }
    }
}

fn cursor_of(t: CursorType) -> Cursor {
    if t == CursorType::HAND {
        Cursor::Hand
    } else if t == CursorType::IBEAM || t == CursorType::VERTICALTEXT {
        Cursor::Text
    } else if t == CursorType::CROSS {
        Cursor::Crosshair
    } else if t == CursorType::COLUMNRESIZE || t == CursorType::EASTWESTRESIZE || t == CursorType::EASTRESIZE || t == CursorType::WESTRESIZE {
        Cursor::ResizeColumn
    } else if t == CursorType::ROWRESIZE || t == CursorType::NORTHSOUTHRESIZE || t == CursorType::NORTHRESIZE || t == CursorType::SOUTHRESIZE {
        Cursor::ResizeRow
    } else if t == CursorType::NOTALLOWED || t == CursorType::NODROP {
        Cursor::NotAllowed
    } else if t == CursorType::GRAB {
        Cursor::Grab
    } else if t == CursorType::GRABBING {
        Cursor::Grabbing
    } else {
        Cursor::Arrow
    }
}

wrap_load_handler! {
    struct Loads {
        shared: Rc<Shared>,
    }

    impl LoadHandler {
        fn on_loading_state_change(&self, browser: Option<&mut Browser>, is_loading: c_int, can_go_back: c_int, can_go_forward: c_int) {
            self.shared.history.set((can_go_back != 0, can_go_forward != 0));
            let url = url_of(browser);
            (self.shared.sink)(if is_loading != 0 { Event::Started(url) } else { Event::Finished(url) });
        }
    }
}

wrap_life_span_handler! {
    struct Opens {
        shared: Rc<Shared>,
    }

    impl LifeSpanHandler {
        /// A link or script asking for a window of its own: the app opens a tab instead.
        fn on_before_popup(
            &self,
            _browser: Option<&mut Browser>,
            _frame: Option<&mut Frame>,
            _popup_id: c_int,
            target_url: Option<&CefString>,
            _target_frame_name: Option<&CefString>,
            _target_disposition: WindowOpenDisposition,
            _user_gesture: c_int,
            _popup_features: Option<&PopupFeatures>,
            _window_info: Option<&mut WindowInfo>,
            _client: Option<&mut Option<Client>>,
            _settings: Option<&mut BrowserSettings>,
            _extra_info: Option<&mut Option<DictionaryValue>>,
            _no_javascript_access: Option<&mut c_int>,
        ) -> c_int {
            let url = target_url.map(|u| u.to_string()).unwrap_or_default();
            if !url.is_empty() {
                (self.shared.sink)(if opens_here(&url) { Event::Open(url) } else { Event::External(url) });
            }
            1
        }
    }
}

wrap_request_handler! {
    struct Links {
        shared: Rc<Shared>,
    }

    impl RequestHandler {
        /// A link to a scheme another app handles goes to the app to confirm, rather than Chromium launching it.
        fn on_before_browse(&self, _browser: Option<&mut Browser>, _frame: Option<&mut Frame>, request: Option<&mut Request>, _user_gesture: c_int, _is_redirect: c_int) -> c_int {
            let url = request.map(|r| CefString::from(&r.url()).to_string()).unwrap_or_default();
            if opens_here(&url) {
                return 0;
            }
            (self.shared.sink)(Event::External(url));
            1
        }

        /// A middle or ⌘-click on a link.
        fn on_open_urlfrom_tab(&self, _browser: Option<&mut Browser>, _frame: Option<&mut Frame>, target_url: Option<&CefString>, _target_disposition: WindowOpenDisposition, _user_gesture: c_int) -> c_int {
            let url = target_url.map(|u| u.to_string()).unwrap_or_default();
            (self.shared.sink)(if opens_here(&url) { Event::Open(url) } else { Event::External(url) });
            1
        }
    }
}
