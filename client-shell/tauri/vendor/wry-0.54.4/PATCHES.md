# wry 0.54.4, as patched by Daal

This directory is an exact copy of the crates.io package `wry` 0.54.4
(MIT OR Apache-2.0, see LICENSE-MIT and LICENSE-APACHE) with the changes
listed below and nothing else. It is used through `[patch.crates-io]` in
`client-shell/tauri/src-tauri/Cargo.toml`.

- Source: crates.io, `wry-0.54.4.crate`, sha256
  `e5a8135d8676225e5744de000d4dff5a082501bf7db6a1c1495034f8c314edbc`
  (the checksum Cargo.lock held before the patch).
- Every change is in `src/android/`, which compiles only for
  `target_os = "android"` (`src/lib.rs`). Desktop builds compile the same
  code as upstream. The Kotlin templates and `build.rs` are untouched, so
  the generated `WryActivity.kt` is byte-identical to upstream.
- Each changed file says so under its licence lines ("Modified by Daal").

## Why (Daal wave 11, lane D, leftover A1)

The app outlives its activity (wave 10): a later activity attaches a new
page through wry's main pipe. Each activity's `android_setup` registers a
new callback for the same process-wide pipe on the UI looper, replacing the
previous one. Upstream, `onActivityDestroy` sends an `OnDestroy` that names
no activity, and any pipe that reads one unregisters itself.

When Android relaunches the activity for a change the manifest cannot
declare (Android 12+: a resource overlay, such as a new wallpaper with the
colour palette on), ActivityThread runs the old activity's `onDestroy` and
the new activity's `onCreate` in one main-thread message. The new pipe is
registered before the old `OnDestroy` is read, so the new pipe read it and
unregistered itself: the page stayed blank, and every later page of the
process was one message out of step. While the VPN keeps such a process,
the channel (bounded at 8) also had no live reader, so the next
`onActivityDestroy` on the UI thread could block on a full channel: an ANR
that kills the process with the tunnel up.

## Changes

- D-W1, activity-scoped OnDestroy (`src/android/main_pipe.rs`,
  `src/android/binding.rs`). `WebViewMessage::OnDestroy` carries a global
  reference to the activity being destroyed. tao-macros passes the JNI
  `this` (that activity) as the `JClass` argument of `onActivityDestroy`;
  tao's `create` stores the same object as the pipe's `activity`. A pipe
  ends only on its own activity's `OnDestroy` (`IsSameObject`); another
  one is ignored and logged. If `IsSameObject` fails the pipe ends, as
  upstream.
- D-W2, non-blocking OnDestroy send (`src/android/main_pipe.rs`
  `MainPipe::try_send`, used by `src/android/binding.rs`).
  `onActivityDestroy` runs on the UI thread, the channel's only reader, so
  it never waits: on a full channel `try_send` hands the `OnDestroy` back
  (D-W4 parks it). Every other sender is unchanged (they run off the UI
  thread and only wait for the reader; dropping their messages would lose
  page updates or leave a plugin call unanswered).
- D-W4, a destroy is never lost (`src/android/main_pipe.rs`
  `park_destroy`, `MainPipe::recv`; `src/android/binding.rs`). A destroy
  that does not fit in the full channel is parked in a static list with no
  wake byte written (a full channel already holds unread wakes). `recv`
  handles this wake's message first (`recv_message`, the upstream body),
  then takes the parked destroys: its own activity's ends the pipe, an
  older activity's is dropped. Without this a dropped destroy left the
  pipe registered on the UI looper, serving later messages against a
  destroyed activity and WebView (review finding android-D-2). A failed
  `new_global_ref` is logged.
- D-W3, a logcat helper (`src/android/main_pipe.rs` `daal_log`): wry logs
  nothing without its `tracing` feature, which Tauri does not enable.
  Lines (tag `wry`): "OnDestroy of an older activity ignored (relaunch)",
  "OnDestroy parked: channel full" and "OnDestroy lost: no global ref".

## How to check this copy

```
R=~/.cargo/registry/src/index.crates.io-1949cf8c6b5b557f
C=~/.cargo/registry/cache/index.crates.io-1949cf8c6b5b557f
sha256sum $C/wry-0.54.4.crate        # = the checksum above
mkdir -p /tmp/w && tar -xzf $C/wry-0.54.4.crate -C /tmp/w
diff -r /tmp/w/wry-0.54.4 $R/wry-0.54.4    # only: Only in $R/...: .cargo-ok
diff -ru $R/wry-0.54.4 client-shell/tauri/vendor/wry-0.54.4
```

The last diff must show only "Only in" lines for `.cargo-ok` (registry)
and `PATCHES.md` (here), and exactly the hunks below.

## The full diff (registry copy -> this copy, PATCHES.md left out)

```diff
diff -ru -x PATCHES.md -x .cargo-ok registry/src/android/binding.rs vendored/src/android/binding.rs
--- registry/src/android/binding.rs
+++ vendored/src/android/binding.rs
@@ -1,6 +1,7 @@
 // Copyright 2020-2023 Tauri Programme within The Commons Conservancy
 // SPDX-License-Identifier: Apache-2.0
 // SPDX-License-Identifier: MIT
+// Modified by Daal: see PATCHES.md at this crate's root.
 
 use http::{
   header::{HeaderName, HeaderValue, CONTENT_LENGTH, CONTENT_TYPE},
@@ -260,9 +261,25 @@
   Ok(*JObject::null())
 }
 
+// Daal patches D-W1, D-W2 and D-W4. tao-macros passes the JNI `this` (the
+// activity being destroyed) as the `JClass` argument. The message names it,
+// so only that activity's pipe ends. It never waits: this runs on the UI
+// thread, the channel's only reader. On a full channel the destroy is
+// parked for the pipe's next wake (never lost: a pipe must not outlive its
+// activity).
 #[allow(non_snake_case)]
-pub unsafe fn onActivityDestroy(_: JNIEnv, _: JClass, _: JObject) {
-  super::MainPipe::send(super::WebViewMessage::OnDestroy);
+pub unsafe fn onActivityDestroy(env: JNIEnv, activity: JClass, _: JObject) {
+  match env.new_global_ref(&activity) {
+    Ok(activity) => {
+      if let Err(super::WebViewMessage::OnDestroy(activity)) =
+        super::MainPipe::try_send(super::WebViewMessage::OnDestroy(activity))
+      {
+        super::main_pipe::park_destroy(activity);
+        super::main_pipe::daal_log(b"OnDestroy parked: channel full\0");
+      }
+    }
+    Err(_) => super::main_pipe::daal_log(b"OnDestroy lost: no global ref\0"),
+  }
 }
 
 #[allow(non_snake_case)]
diff -ru -x PATCHES.md -x .cargo-ok registry/src/android/main_pipe.rs vendored/src/android/main_pipe.rs
--- registry/src/android/main_pipe.rs
+++ vendored/src/android/main_pipe.rs
@@ -1,6 +1,7 @@
 // Copyright 2020-2023 Tauri Programme within The Commons Conservancy
 // SPDX-License-Identifier: Apache-2.0
 // SPDX-License-Identifier: MIT
+// Modified by Daal: see PATCHES.md at this crate's root.
 
 use crate::{Error, InitializationScript, RGBA};
 use crossbeam_channel::*;
@@ -47,7 +48,54 @@
     }
   }
 
+  /// Like [`Self::send`], but never waits: when the channel is full (or
+  /// gone) the message is handed back. For the Android UI thread, which is
+  /// the channel's only reader: a blocking send there on a full channel
+  /// would wait on itself (an ANR). (Daal patch D-W2.)
+  pub(crate) fn try_send(message: WebViewMessage) -> Result<(), WebViewMessage> {
+    let size = std::mem::size_of::<bool>();
+    if let Err(e) = CHANNEL.0.try_send(message) {
+      return Err(e.into_inner());
+    }
+    unsafe {
+      libc::write(
+        MAIN_PIPE[1].as_raw_fd(),
+        &true as *const _ as *const _,
+        size,
+      )
+    };
+    Ok(())
+  }
+
+  /// Handles the message of one wake, then any destroy parked by
+  /// [`park_destroy`] (Daal patch D-W4): a parked destroy of this pipe's
+  /// own activity ends it, one of an older activity is dropped. Checked
+  /// only after this wake's message, so wake bytes and messages stay in
+  /// step for the next pipe.
   pub fn recv(&mut self) -> JniResult<MainPipeState> {
+    let state = self.recv_message()?;
+    if let MainPipeState::Destroyed = state {
+      return Ok(state);
+    }
+    let parked = std::mem::take(
+      &mut *PARKED_DESTROY
+        .lock()
+        .unwrap_or_else(|poisoned| poisoned.into_inner()),
+    );
+    let activity = self.activity.as_obj();
+    for destroyed in parked {
+      if self
+        .env
+        .is_same_object(activity, destroyed.as_obj())
+        .unwrap_or(true)
+      {
+        return Ok(MainPipeState::Destroyed);
+      }
+    }
+    Ok(state)
+  }
+
+  fn recv_message(&mut self) -> JniResult<MainPipeState> {
     let activity = self.activity.as_obj();
     if let Ok(message) = CHANNEL.1.recv() {
       match message {
@@ -376,8 +424,23 @@
             .unwrap();
           }
         }
-        WebViewMessage::OnDestroy => {
-          return Ok(MainPipeState::Destroyed);
+        WebViewMessage::OnDestroy(destroyed) => {
+          // Daal patch D-W1. Only this pipe's own activity ends it. On a
+          // relaunch (Android 12+: a resource overlay change, such as a
+          // new wallpaper with the colour palette on) the old activity's
+          // onDestroy and the new activity's onCreate run in one
+          // main-thread message, so the new pipe has already replaced the
+          // old one on the looper when the old OnDestroy is read here.
+          // `unwrap_or(true)` keeps upstream behaviour if IsSameObject
+          // fails.
+          let own = self
+            .env
+            .is_same_object(activity, destroyed.as_obj())
+            .unwrap_or(true);
+          if own {
+            return Ok(MainPipeState::Destroyed);
+          }
+          daal_log(b"OnDestroy of an older activity ignored (relaunch)\0");
         }
       }
     }
@@ -457,7 +520,8 @@
   LoadHtml(String),
   Reload,
   ClearAllBrowsingData,
-  OnDestroy,
+  /// The activity being destroyed (Daal patch D-W1).
+  OnDestroy(GlobalRef),
 }
 
 pub(crate) struct CreateWebViewAttributes {
@@ -482,3 +546,41 @@
 
 #[cfg(feature = "tracing")]
 unsafe impl Send for SendEnteredSpan {}
+
+/// Destroys that did not fit in the full channel (Daal patch D-W4). A full
+/// channel already holds at least one unread wake, so the pipe's next
+/// [`MainPipe::recv`] takes them; no wake byte is written for them.
+static PARKED_DESTROY: std::sync::Mutex<Vec<GlobalRef>> = std::sync::Mutex::new(Vec::new());
+
+/// Parks the destroy of `activity` for the registered pipe's next wake,
+/// when [`MainPipe::try_send`] found the channel full: an activity-scoped
+/// destroy is never lost, so a pipe never outlives its activity.
+/// (Daal patch D-W4.)
+pub(crate) fn park_destroy(activity: GlobalRef) {
+  PARKED_DESTROY
+    .lock()
+    .unwrap_or_else(|poisoned| poisoned.into_inner())
+    .push(activity);
+}
+
+/// Writes `msg` (which must end in NUL) to logcat under the tag "wry", at
+/// warning level. wry has no logger without its `tracing` feature.
+/// (Daal patch D-W3.)
+pub(crate) fn daal_log(msg: &[u8]) {
+  debug_assert_eq!(msg.last(), Some(&0));
+  #[link(name = "log")]
+  extern "C" {
+    fn __android_log_write(
+      prio: libc::c_int,
+      tag: *const libc::c_char,
+      text: *const libc::c_char,
+    ) -> libc::c_int;
+  }
+  unsafe {
+    __android_log_write(
+      5, // ANDROID_LOG_WARN
+      b"wry\0".as_ptr() as *const _,
+      msg.as_ptr() as *const _,
+    )
+  };
+}
```
