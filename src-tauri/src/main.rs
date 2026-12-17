// Thin shell: window, tray, shortcut and toasts. All logic lives in the Go worker.
#![cfg_attr(not(debug_assertions), windows_subsystem = "windows")]

use std::sync::Mutex;
use tauri::menu::{Menu, MenuItem};
use tauri::tray::{MouseButton, MouseButtonState, TrayIconBuilder, TrayIconEvent};
use tauri::{AppHandle, Emitter, Manager, State, WindowEvent};
use tauri_plugin_global_shortcut::{GlobalShortcutExt, ShortcutState};
use tauri_plugin_notification::NotificationExt;
use tauri_plugin_shell::process::{CommandChild, CommandEvent};
use tauri_plugin_shell::ShellExt;

struct Worker(Mutex<CommandChild>);

/// Passes one JSON command line from the UI to the worker.
#[tauri::command]
fn send(line: String, worker: State<Worker>) -> Result<(), String> {
    let mut child = worker.0.lock().map_err(|e| e.to_string())?;
    child.write(format!("{line}\n").as_bytes()).map_err(|e| e.to_string())
}

/// Starts the installer's uninstaller, then quits so it can remove the files.
#[tauri::command]
fn uninstall(app: AppHandle) -> Result<(), String> {
    let exe = std::env::current_exe().map_err(|e| e.to_string())?;
    let uninstaller = exe.with_file_name("uninstall.exe");
    if !uninstaller.exists() {
        return Err("This copy was not installed, so there is nothing to uninstall.".into());
    }
    std::process::Command::new(uninstaller).spawn().map_err(|e| e.to_string())?;
    app.exit(0);
    Ok(())
}

const RUN_KEY: &str = r"HKCU\Software\Microsoft\Windows\CurrentVersion\Run";

#[cfg(windows)]
fn reg(args: &[&str]) -> std::io::Result<std::process::Output> {
    use std::os::windows::process::CommandExt;
    std::process::Command::new("reg").args(args).creation_flags(0x0800_0000).output() // no console window
}

/// Tells whether NotiBai starts with Windows. With `enable`, changes that first and returns the new state.
#[cfg(windows)]
#[tauri::command]
fn startup(enable: Option<bool>) -> Result<bool, String> {
    let is_on = || reg(&["query", RUN_KEY, "/v", "NotiBai"]).map(|o| o.status.success()).unwrap_or(false);
    let Some(want) = enable else { return Ok(is_on()) };
    if cfg!(debug_assertions) {
        return Err("Start with Windows only works in the installed app.".into());
    }
    if want {
        let exe = std::env::current_exe().map_err(|e| e.to_string())?;
        let command = format!("\"{}\"", exe.display());
        reg(&["add", RUN_KEY, "/v", "NotiBai", "/t", "REG_SZ", "/d", &command, "/f"]).map_err(|e| e.to_string())?;
    } else if is_on() {
        reg(&["delete", RUN_KEY, "/v", "NotiBai", "/f"]).map_err(|e| e.to_string())?;
    }
    if is_on() == want {
        Ok(want)
    } else {
        Err("Windows did not accept the change.".into())
    }
}

#[cfg(not(windows))]
#[tauri::command]
fn startup(_enable: Option<bool>) -> Result<bool, String> {
    Err("Start with Windows is only available on Windows.".into())
}

fn show(app: &AppHandle) {
    if let Some(w) = app.get_webview_window("main") {
        let _ = w.set_focusable(true);
        let _ = w.show();
        let _ = w.set_focus();
    }
}

/// The pop-up for a new task. "show" puts the hidden widget on screen without taking keyboard
/// focus from whatever is being typed in, "keep" lets the person start using it, and "hide"
/// puts it away again.
#[tauri::command]
fn popup(app: AppHandle, mode: String) {
    let Some(w) = app.get_webview_window("main") else { return };
    match mode.as_str() {
        "show" => {
            let _ = w.set_focusable(false);
            let _ = w.show();
        }
        "keep" => {
            let _ = w.set_focusable(true);
            let _ = w.set_focus();
        }
        _ => {
            let _ = w.set_focusable(true);
            let _ = w.hide();
        }
    }
}

fn toggle(app: &AppHandle) {
    if let Some(w) = app.get_webview_window("main") {
        if w.is_visible().unwrap_or(false) {
            let _ = w.set_focusable(true);
            let _ = w.hide();
        } else {
            show(app);
        }
    }
}

fn main() {
    tauri::Builder::default()
        .plugin(tauri_plugin_single_instance::init(|app, _, _| show(app)))
        .plugin(tauri_plugin_shell::init())
        .plugin(tauri_plugin_dialog::init())
        .plugin(tauri_plugin_notification::init())
        .plugin(
            tauri_plugin_global_shortcut::Builder::new()
                .with_handler(|app, _, event| {
                    if event.state == ShortcutState::Pressed {
                        toggle(app);
                    }
                })
                .build(),
        )
        .invoke_handler(tauri::generate_handler![send, uninstall, startup, popup])
        .on_window_event(|window, event| {
            if let WindowEvent::CloseRequested { api, .. } = event {
                api.prevent_close();
                let _ = window.hide();
            }
        })
        .setup(|app| {
            let (mut events, child) = app.shell().sidecar("notibai-worker")?.spawn()?;
            // The worker exits by itself when this pipe closes.
            app.manage(Worker(Mutex::new(child)));

            let handle = app.handle().clone();
            tauri::async_runtime::spawn(async move {
                while let Some(event) = events.recv().await {
                    match event {
                        CommandEvent::Stdout(bytes) => {
                            let Ok(msg) = serde_json::from_slice::<serde_json::Value>(&bytes) else {
                                continue;
                            };
                            if msg["type"] == "alert" {
                                if msg["toast"].as_bool().unwrap_or(false) {
                                    let _ = handle
                                        .notification()
                                        .builder()
                                        .title(msg["title"].as_str().unwrap_or("NotiBai"))
                                        .body(msg["body"].as_str().unwrap_or(""))
                                        .show();
                                }
                                // The UI shrinks the window to an island first, then asks to show it, so the
                                // full widget never flashes up. It hides it again after a few seconds.
                                let mut payload = msg.clone();
                                let hidden = handle
                                    .get_webview_window("main")
                                    .map(|w| !w.is_visible().unwrap_or(true))
                                    .unwrap_or(false);
                                payload["wasHidden"] = serde_json::Value::Bool(hidden);
                                let _ = handle.emit("alert", payload);
                            } else {
                                let name = if msg["type"] == "wiped" { "wiped" } else { "worker" };
                                let _ = handle.emit(name, msg);
                            }
                        }
                        CommandEvent::Terminated(_) => {
                            let _ = handle.emit("worker-stopped", ());
                        }
                        _ => {}
                    }
                }
            });

            let toggle_item = MenuItem::with_id(app, "toggle", "Show or hide (Ctrl+Alt+N)", true, None::<&str>)?;
            let settings_item = MenuItem::with_id(app, "settings", "Settings", true, None::<&str>)?;
            let quit_item = MenuItem::with_id(app, "quit", "Quit NotiBai", true, None::<&str>)?;
            let menu = Menu::with_items(app, &[&toggle_item, &settings_item, &quit_item])?;
            TrayIconBuilder::new()
                .icon(app.default_window_icon().cloned().ok_or("missing icon")?)
                .tooltip("NotiBai")
                .menu(&menu)
                .show_menu_on_left_click(false)
                .on_menu_event(|app, event| match event.id.as_ref() {
                    "toggle" => toggle(app),
                    "settings" => {
                        show(app);
                        let _ = app.emit("open-settings", ());
                    }
                    "quit" => app.exit(0),
                    _ => {}
                })
                .on_tray_icon_event(|tray, event| {
                    if let TrayIconEvent::Click { button: MouseButton::Left, button_state: MouseButtonState::Up, .. } = event {
                        toggle(tray.app_handle());
                    }
                })
                .build(app)?;

            // Another program may own the shortcut; the tray still works.
            if let Err(e) = app.global_shortcut().register("Ctrl+Alt+N") {
                eprintln!("shortcut unavailable: {e}");
            }
            Ok(())
        })
        .run(tauri::generate_context!())
        .expect("failed to start NotiBai");
}
