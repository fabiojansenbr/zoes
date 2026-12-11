//! `libcef.so`, loaded when Chromium is first needed rather than with the app: linked, it costs every launch ~45 MB
//! even when no page opens. The app defines CEF's C functions itself, each a jump through a slot that [`load`] fills
//! from the library, so nothing links against it.

use std::ffi::{CStr, CString, c_void};
use std::sync::OnceLock;
use std::sync::atomic::{AtomicPtr, Ordering};

/// Loads `libcef.so`, found by the app's runpath (beside it, in `cef/`), and points every CEF function at it. Call
/// before any of them; later calls return the first's result.
pub(super) fn load() -> Result<(), String> {
    static LOADED: OnceLock<Result<(), String>> = OnceLock::new();
    LOADED.get_or_init(|| unsafe { open() }).clone()
}

/// # Safety
/// Runs `libcef.so`'s initializers, so once per process, before any CEF function is called.
unsafe fn open() -> Result<(), String> {
    let error = || unsafe { CStr::from_ptr(libc::dlerror()) }.to_string_lossy().into_owned();
    // SAFETY: a valid C string; the handle stays open for the life of the process.
    let library = unsafe { libc::dlopen(c"libcef.so".as_ptr(), libc::RTLD_NOW | libc::RTLD_LOCAL) };
    if library.is_null() {
        return Err(error());
    }
    for (name, slot) in NAMES.iter().zip(slots()) {
        let name = CString::new(*name).map_err(|e| e.to_string())?;
        // SAFETY: an open handle and a valid C string.
        let function = unsafe { libc::dlsym(library, name.as_ptr()) };
        if function.is_null() {
            return Err(format!("libcef.so has no {}", name.to_string_lossy()));
        }
        slot.store(function, Ordering::Release);
    }
    Ok(())
}

fn slots() -> &'static [AtomicPtr<c_void>; NAMES.len()] {
    unsafe extern "C" {
        static zoes_cef_slots: [AtomicPtr<c_void>; NAMES.len()];
    }
    // SAFETY: defined below, one pointer-sized slot per name, in order.
    unsafe { &zoes_cef_slots }
}

/// Defines each CEF function as a jump through its slot, and the slots, null until [`load`].
macro_rules! trampolines {
    ($($name:ident)*) => {
        const NAMES: [&str; [$(stringify!($name)),*].len()] = [$(stringify!($name)),*];

        #[cfg(target_arch = "x86_64")]
        std::arch::global_asm!(
            ".pushsection .text.zoes_cef,\"ax\",@progbits",
            $(
                concat!(".globl ", stringify!($name)),
                concat!(".hidden ", stringify!($name)),
                concat!(".type ", stringify!($name), ",@function"),
                concat!(stringify!($name), ":"),
                concat!("jmp qword ptr [rip + zoes_cef_slot_", stringify!($name), "]"),
            )*
            ".popsection",
            ".pushsection .data.zoes_cef,\"aw\",@progbits",
            ".balign 8",
            ".globl zoes_cef_slots",
            ".hidden zoes_cef_slots",
            "zoes_cef_slots:",
            $(concat!("zoes_cef_slot_", stringify!($name), ": .quad 0"),)*
            ".popsection",
        );

        #[cfg(target_arch = "aarch64")]
        std::arch::global_asm!(
            ".pushsection .text.zoes_cef,\"ax\",@progbits",
            $(
                concat!(".globl ", stringify!($name)),
                concat!(".hidden ", stringify!($name)),
                concat!(".type ", stringify!($name), ",%function"),
                concat!(stringify!($name), ":"),
                concat!("adrp x16, zoes_cef_slot_", stringify!($name)),
                concat!("ldr x16, [x16, :lo12:zoes_cef_slot_", stringify!($name), "]"),
                "br x16",
            )*
            ".popsection",
            ".pushsection .data.zoes_cef,\"aw\",@progbits",
            ".balign 8",
            ".globl zoes_cef_slots",
            ".hidden zoes_cef_slots",
            "zoes_cef_slots:",
            $(concat!("zoes_cef_slot_", stringify!($name), ": .quad 0"),)*
            ".popsection",
        );
    };
}

// Every function cef-dll-sys declares for Linux (its bindings' `pub fn cef_…`); all of them are in libcef.so.
trampolines! {
    cef_add_cross_origin_whitelist_entry
    cef_api_hash
    cef_api_version
    cef_base64_decode
    cef_base64_encode
    cef_basetime_now
    cef_begin_tracing
    cef_binary_value_create
    cef_browser_host_create_browser
    cef_browser_host_create_browser_sync
    cef_browser_host_get_browser_by_identifier
    cef_browser_view_create
    cef_browser_view_get_for_browser
    cef_clear_cross_origin_whitelist
    cef_clear_scheme_handler_factories
    cef_command_line_create
    cef_command_line_get_global
    cef_component_updater_get
    cef_cookie_manager_get_global_manager
    cef_crash_reporting_enabled
    cef_create_directory
    cef_create_new_temp_directory
    cef_create_temp_directory_in_directory
    cef_create_url
    cef_currently_on
    cef_delete_file
    cef_dictionary_value_create
    cef_directory_exists
    cef_display_convert_screen_point_from_pixels
    cef_display_convert_screen_point_to_pixels
    cef_display_convert_screen_rect_from_pixels
    cef_display_convert_screen_rect_to_pixels
    cef_display_get_alls
    cef_display_get_count
    cef_display_get_matching_bounds
    cef_display_get_nearest_point
    cef_display_get_primary
    cef_do_message_loop_work
    cef_drag_data_create
    cef_end_tracing
    cef_execute_process
    cef_format_url_for_security_display
    cef_get_current_platform_thread_handle
    cef_get_current_platform_thread_id
    cef_get_exit_code
    cef_get_extensions_for_mime_type
    cef_get_mime_type
    cef_get_path
    cef_get_temp_directory
    cef_get_xdisplay
    cef_id_for_command_id_name
    cef_id_for_pack_resource_name
    cef_id_for_pack_string_name
    cef_image_create
    cef_initialize
    cef_is_cert_status_error
    cef_is_rtl
    cef_label_button_create
    cef_launch_process
    cef_list_value_create
    cef_load_crlsets_file
    cef_media_router_get_global
    cef_menu_button_create
    cef_menu_model_create
    cef_now_from_system_trace_time
    cef_panel_create
    cef_parse_json
    cef_parse_jsonand_return_error
    cef_parse_json_buffer
    cef_parse_url
    cef_post_data_create
    cef_post_data_element_create
    cef_post_delayed_task
    cef_post_task
    cef_preference_manager_get_chrome_variations_as_strings
    cef_preference_manager_get_chrome_variations_as_switches
    cef_preference_manager_get_global
    cef_print_settings_create
    cef_process_message_create
    cef_quit_message_loop
    cef_register_scheme_handler_factory
    cef_remove_cross_origin_whitelist_entry
    cef_request_context_cef_create_context_shared
    cef_request_context_create_context
    cef_request_context_get_global_context
    cef_request_create
    cef_resolve_url
    cef_resource_bundle_get_global
    cef_response_create
    cef_run_message_loop
    cef_scroll_view_create
    cef_server_create
    cef_set_crash_key_value
    cef_set_nestable_tasks_allowed
    cef_shared_process_message_builder_create
    cef_shutdown
    cef_stream_reader_create_for_data
    cef_stream_reader_create_for_file
    cef_stream_reader_create_for_handler
    cef_stream_writer_create_for_file
    cef_stream_writer_create_for_handler
    cef_string_ascii_to_utf16
    cef_string_ascii_to_wide
    cef_string_list_alloc
    cef_string_list_append
    cef_string_list_clear
    cef_string_list_copy
    cef_string_list_free
    cef_string_list_size
    cef_string_list_value
    cef_string_map_alloc
    cef_string_map_append
    cef_string_map_clear
    cef_string_map_find
    cef_string_map_free
    cef_string_map_key
    cef_string_map_size
    cef_string_map_value
    cef_string_multimap_alloc
    cef_string_multimap_append
    cef_string_multimap_clear
    cef_string_multimap_enumerate
    cef_string_multimap_find_count
    cef_string_multimap_free
    cef_string_multimap_key
    cef_string_multimap_size
    cef_string_multimap_value
    cef_string_userfree_utf16_alloc
    cef_string_userfree_utf16_free
    cef_string_userfree_utf8_alloc
    cef_string_userfree_utf8_free
    cef_string_userfree_wide_alloc
    cef_string_userfree_wide_free
    cef_string_utf16_clear
    cef_string_utf16_cmp
    cef_string_utf16_set
    cef_string_utf16_to_lower
    cef_string_utf16_to_upper
    cef_string_utf16_to_utf8
    cef_string_utf16_to_wide
    cef_string_utf8_clear
    cef_string_utf8_cmp
    cef_string_utf8_set
    cef_string_utf8_to_utf16
    cef_string_utf8_to_wide
    cef_string_wide_clear
    cef_string_wide_cmp
    cef_string_wide_set
    cef_string_wide_to_utf16
    cef_string_wide_to_utf8
    cef_task_manager_get
    cef_task_runner_get_for_current_thread
    cef_task_runner_get_for_thread
    cef_textfield_create
    cef_thread_create
    cef_time_delta
    cef_time_from_basetime
    cef_time_from_doublet
    cef_time_from_timet
    cef_time_now
    cef_time_to_basetime
    cef_time_to_doublet
    cef_time_to_timet
    cef_uridecode
    cef_uriencode
    cef_urlrequest_create
    cef_v8_backing_store_create
    cef_v8_context_get_current_context
    cef_v8_context_get_entered_context
    cef_v8_context_in_context
    cef_v8_stack_trace_get_current
    cef_v8_value_create_array
    cef_v8_value_create_array_buffer
    cef_v8_value_create_array_buffer_from_backing_store
    cef_v8_value_create_array_buffer_with_copy
    cef_v8_value_create_bool
    cef_v8_value_create_date
    cef_v8_value_create_double
    cef_v8_value_create_function
    cef_v8_value_create_int
    cef_v8_value_create_null
    cef_v8_value_create_object
    cef_v8_value_create_promise
    cef_v8_value_create_string
    cef_v8_value_create_uint
    cef_v8_value_create_undefined
    cef_value_create
    cef_waitable_event_create
    cef_window_create_top_level
    cef_write_json
    cef_xml_reader_create
    cef_zip_directory
    cef_zip_reader_create
}

#[cfg(test)]
mod tests {
    use super::NAMES;

    #[test]
    fn each_function_has_one_slot() {
        let mut names = NAMES.to_vec();
        names.sort_unstable();
        names.dedup();
        assert_eq!(names.len(), NAMES.len());
        assert!(NAMES.iter().all(|n| n.starts_with("cef_")));
    }
}
