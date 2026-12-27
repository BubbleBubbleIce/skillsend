#![cfg_attr(not(debug_assertions), windows_subsystem = "windows")]

use std::sync::Mutex;

use tauri::{Manager, RunEvent};
use tauri_plugin_shell::process::{CommandChild, CommandEvent};
use tauri_plugin_shell::ShellExt;

/// Owns the Go sidecar so it can be stopped when the last window closes.
struct SidecarState(Mutex<Option<CommandChild>>);

fn main() {
    let app = tauri::Builder::default()
        .plugin(tauri_plugin_shell::init())
        .setup(|app| {
            let handle = app.handle().clone();
            let sidecar = match app.shell().sidecar("skillsend") {
                Ok(command) => command,
                Err(error) => {
                    show_startup_error(
                        &handle,
                        &format!("Could not find the bundled Skillberth engine: {error}"),
                    );
                    return Ok(());
                }
            };

            let (mut events, child) = match sidecar
                .env("SKILLBERTH_DESKTOP", app.package_info().version.to_string())
                .args([
                    "ui",
                    "--addr",
                    "127.0.0.1:0",
                    "--no-open",
                    "--exit-on-stdin-close",
                ])
                .spawn()
            {
                Ok(spawned) => spawned,
                Err(error) => {
                    show_startup_error(
                        &handle,
                        &format!("Could not start the local Skillberth engine: {error}"),
                    );
                    return Ok(());
                }
            };
            app.manage(SidecarState(Mutex::new(Some(child))));

            tauri::async_runtime::spawn(async move {
                let mut ui_url: Option<String> = None;
                let mut diagnostics = String::new();
                let mut exit_detail: Option<String> = None;

                while ui_url.is_none() && exit_detail.is_none() {
                    match events.recv().await {
                        Some(CommandEvent::Stdout(bytes)) => {
                            let text = String::from_utf8_lossy(&bytes);
                            eprintln!("[skillsend] {text}");
                            for line in text.lines() {
                                if let Some(url) = extract_http_url(line) {
                                    ui_url = Some(url);
                                    break;
                                }
                            }
                        }
                        Some(CommandEvent::Stderr(bytes)) => {
                            let text = String::from_utf8_lossy(&bytes);
                            eprintln!("[skillsend stderr] {text}");
                            diagnostics.push_str(&text);
                            if diagnostics.len() > 4000 {
                                let cut = diagnostics.len() - 4000;
                                diagnostics.drain(..cut);
                            }
                        }
                        Some(CommandEvent::Terminated(payload)) => {
                            exit_detail = Some(format!("{payload:?}"));
                        }
                        Some(_) => {}
                        None => {
                            exit_detail = Some("event stream closed".to_string());
                        }
                    }
                }

                let Some(url) = ui_url else {
                    let mut message =
                        "The local Skillberth engine stopped before the window could open.".to_string();
                    if let Some(detail) = exit_detail {
                        message.push_str(&format!("\nExit: {detail}"));
                    }
                    let diagnostics = diagnostics.trim();
                    if !diagnostics.is_empty() {
                        message.push_str("\n\n");
                        message.push_str(diagnostics);
                    }
                    show_startup_error(&handle, &message);
                    return;
                };

                let Some(window) = handle.get_webview_window("main") else {
                    eprintln!("skillsend desktop: main window was not created");
                    return;
                };
                match url.parse() {
                    Ok(parsed) => match window.navigate(parsed) {
                        Ok(()) => {
                            let _ = window.show();
                            let _ = window.set_focus();
                            eprintln!("skillsend desktop: opened {url}");
                        }
                        Err(error) => {
                            show_startup_error(
                                &handle,
                                &format!("Could not open the local Skillberth UI at {url}: {error}"),
                            );
                        }
                    },
                    Err(error) => {
                        show_startup_error(
                            &handle,
                            &format!("The local Skillberth engine returned an invalid address {url}: {error}"),
                        );
                    }
                }
            });

            Ok(())
        })
        .build(tauri::generate_context!())
        .expect("error while building the Skillberth desktop app");

    app.run(|app_handle, event| {
        if let RunEvent::Exit = event {
            if let Some(state) = app_handle.try_state::<SidecarState>() {
                if let Ok(mut guard) = state.0.lock() {
                    if let Some(child) = guard.take() {
                        let _ = child.kill();
                    }
                }
            }
        }
    });
}

fn extract_http_url(line: &str) -> Option<String> {
    let start = line.find("http://")?;
    let rest = &line[start..];
    let end = rest.find(char::is_whitespace).unwrap_or(rest.len());
    let url = rest[..end].trim_end_matches(|c: char| !c.is_ascii_graphic());
    if url.len() > "http://".len() {
        Some(url.to_string())
    } else {
        None
    }
}

/// Show an error on the hidden splash page. The page checks the global on
/// load, so this works whether the document has finished loading yet or not.
fn show_startup_error(handle: &tauri::AppHandle, message: &str) {
    eprintln!("skillsend desktop: {message}");
    if let Some(window) = handle.get_webview_window("main") {
        let encoded = serde_json::to_string(message).unwrap_or_else(|_| "\"Startup error\"".into());
        let script = format!(
            "window.__skillsendStartupError = {encoded}; \
             if (typeof window.applyStartupError === 'function') window.applyStartupError({encoded});"
        );
        let _ = window.eval(&script);
        let _ = window.show();
        let _ = window.set_focus();
    }
}
