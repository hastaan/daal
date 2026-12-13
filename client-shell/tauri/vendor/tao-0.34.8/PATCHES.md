# tao 0.34.8, as patched by Daal

This directory is an exact copy of the crates.io package `tao` 0.34.8
(Apache-2.0, see LICENSE and LICENSE.spdx) with the changes listed below
and nothing else. It is used through `[patch.crates-io]` in
`client-shell/tauri/src-tauri/Cargo.toml`.

- Source: crates.io, `tao-0.34.8.crate`, sha256
  `9103edf55f2da3c82aea4c7fab7c4241032bfeea0e71fa557d98e00e7ce7cc20`
  (the checksum Cargo.lock held before the patch).
- The changes are in `src/platform_impl/android/ndk_glue.rs` and
  `src/platform_impl/android/mod.rs`, which compile only for Android.
  Desktop builds compile the same code as upstream.
- Each changed file says so under its licence lines ("Modified by Daal").

## Why (Daal wave 11, lane D, leftover A2)

The app outlives its activity (wave 10), so `create` runs once for every
activity of the process. Upstream, each run made a new pipe, `dup2`ed it
over stdout and stderr, and spawned a reader thread (logcat tag
`RustStdoutStderr`). The old reader owns its pipe's write end too, so it
never sees end-of-file: every re-created activity left one thread and two
fds behind for the life of the process.

## Why (Daal wave 11 repair, review finding android-D-1)

Android may create a new activity before it destroys a finishing old one
(Back on the root activity finishes it; a quick reopen creates the new
instance before the old one's deferred `onDestroy`). Upstream, the new
`create` called `ndk_context::initialize_android_context` while the old
context was still set, hitting ndk-context's `assert!(previous.is_none())`
inside an `extern "C"` JNI function: an abort, which takes the VPN service
and the tunnel with it. Even without the assert, the old activity's late
`destroy` released the new activity's context and window manager.

Its `Destroy` event must still go out: in tauri-runtime-wry it is what
removes the app's old `main` window, and Daal's `reattach_ui`
(src-tauri/src/lib.rs) builds the new activity's page only once that
window is gone. Swallowing it (the first repair) left the new activity a
blank page for good (re-review finding repair-D-T2-blank-page).

## Why (Daal wave 12, REOPEN-BLANK)

About 2 in 11 reopens after a Recents swipe showed a blank white page.
The page build that `reattach_ui` posts with `run_on_main_thread` (a
user event: `EventLoopProxy::send_event` queues it, then
`ALooper_wake`s the event-loop thread) ran only when the next activity's
create woke the loop again; it then attached to that newer activity, and
the newer activity's own build failed with "a webview with label `main`
already exists".

The wake was lost. `run_return` waits with `ALooper_pollAll` and drained
the user channel only when the poll returned `ALOOPER_POLL_WAKE`. The
lifecycle events (start, resume, focus, destroy) write to the event pipe,
registered on the same looper with ident 0. When the pipe is readable and
the wake arrives in the same poll, the looper reads the wake's eventfd
but returns the pipe's ident first and drops the wake result, so the
queued task waited for some later wake. A reattach posts its build in
the same few milliseconds as the new activity's start, resume and focus
bytes, hence the intermittent blank page. The NDK's `android/looper.h`
documents it: "ALooper_pollAll will not wake in response to ALooper_wake
calls if it also handles another event at the same time", and its fix is
to "treat all return values as if they also indicate ALOOPER_POLL_WAKE".

(The page-less activity's destroy also logged no "activity gone": its
`Destroyed` event was processed, but tauri-runtime-wry sends
`ExitRequested` only when it removes a window, and there was none.)

## Changes

- D-T1, stdout/stderr redirect once per process
  (`src/platform_impl/android/ndk_glue.rs`, `create`): the redirect and
  its reader thread run inside a `std::sync::Once`. The body is unchanged
  (re-indented); `diff -rw` shows only the `Once` wrapper and comments.
- D-T2, activity-scoped context (`src/platform_impl/android/ndk_glue.rs`,
  `CURRENT_ACTIVITY`, `create`, `destroy`). `create` records its activity
  as the current one; if one is already recorded (an older activity not
  destroyed yet) it releases that context before initializing its own.
  `destroy` (tao-macros passes the JNI `this`, the activity being
  destroyed, as the `JClass` argument) always wakes `Destroy`, as
  upstream, so the old window ends and the new page can be attached. It
  releases the context and window manager only when that activity
  `IsSameObject` the current one; an older activity's late destroy keeps
  the new activity's. A destroy with no current activity (its own destroy
  already ran) does nothing. If `IsSameObject` fails, upstream behaviour
  is kept. In the usual order (destroy, then create) nothing differs from
  upstream. Lines (tag `tao`): "create before the older activity's
  destroy: context replaced", "destroy of an older activity: its window
  ends, the current one kept" and "destroy with no current activity:
  ignored".
- D-T3, user events drained on every pass
  (`src/platform_impl/android/mod.rs`, `run_return`): the
  `while let Ok(event) = self.receiver.try_recv()` loop moved out of the
  `Some(EventSource::User)` arm to right after the event-source `match`,
  so it runs after every poll, whatever it returned (pipe event, input,
  wake or timeout). FIFO order is kept, and delivery is never later than
  upstream. `send_event` queues before it wakes, so a wake that was read
  always finds its event in the queue.

## How to check this copy

```
R=~/.cargo/registry/src/index.crates.io-1949cf8c6b5b557f
C=~/.cargo/registry/cache/index.crates.io-1949cf8c6b5b557f
sha256sum $C/tao-0.34.8.crate        # = the checksum above
mkdir -p /tmp/t && tar -xzf $C/tao-0.34.8.crate -C /tmp/t
diff -r /tmp/t/tao-0.34.8 $R/tao-0.34.8    # only: Only in $R/...: .cargo-ok
diff -ru $R/tao-0.34.8 client-shell/tauri/vendor/tao-0.34.8
```

The last diff must show only "Only in" lines for `.cargo-ok` (registry)
and `PATCHES.md` (here), and exactly the hunks below.

## The full diff (registry copy -> this copy, PATCHES.md left out)

```diff
diff -ru -x PATCHES.md -x .cargo-ok registry/src/platform_impl/android/mod.rs vendored/src/platform_impl/android/mod.rs
--- registry/src/platform_impl/android/mod.rs
+++ vendored/src/platform_impl/android/mod.rs
@@ -1,6 +1,7 @@
 // Copyright 2014-2021 The winit contributors
 // Copyright 2021-2023 Tauri Programme within The Commons Conservancy
 // SPDX-License-Identifier: Apache-2.0
+// Modified by Daal: see PATCHES.md at this crate's root.
 
 #![cfg(target_os = "android")]
 use crate::{
@@ -292,17 +293,24 @@
             }
           }
         }
-        Some(EventSource::User) => {
-          while let Ok(event) = self.receiver.try_recv() {
-            call_event_handler!(
-              event_handler,
-              self.window_target(),
-              control_flow,
-              event::Event::UserEvent(event)
-            );
-          }
-        }
-        None => {}
+        // User events: drained below, on every pass (Daal patch D-T3).
+        Some(EventSource::User) | None => {}
+      }
+
+      // Daal patch D-T3: drain user events on every pass, not only when
+      // the looper reports a wake. ALooper_pollAll returns the event
+      // pipe's ident ahead of ALOOPER_POLL_WAKE when both are ready in one
+      // poll, and the wake (its eventfd already read) is gone: a user
+      // event (a run_on_main_thread task) then waited for the next wake.
+      // The NDK's looper.h documents this; its fix is to treat every
+      // return as a wake.
+      while let Ok(event) = self.receiver.try_recv() {
+        call_event_handler!(
+          event_handler,
+          self.window_target(),
+          control_flow,
+          event::Event::UserEvent(event)
+        );
       }
 
       call_event_handler!(
diff -ru -x PATCHES.md -x .cargo-ok registry/src/platform_impl/android/ndk_glue.rs vendored/src/platform_impl/android/ndk_glue.rs
--- registry/src/platform_impl/android/ndk_glue.rs
+++ vendored/src/platform_impl/android/ndk_glue.rs
@@ -1,6 +1,7 @@
 // Copyright 2014-2021 The winit contributors
 // Copyright 2021-2023 Tauri Programme within The Commons Conservancy
 // SPDX-License-Identifier: Apache-2.0
+// Modified by Daal: see PATCHES.md at this crate's root.
 
 pub use jni::{
   self,
@@ -124,6 +125,25 @@
 static CONTENT_RECT: Lazy<RwLock<Rect>> = Lazy::new(|| Default::default());
 static LOOPER: Lazy<Mutex<Option<ForeignLooper>>> = Lazy::new(|| Default::default());
 
+// Daal patch D-T2: the activity whose context and window manager are
+// current (set by `create`, cleared by that same activity's `destroy`).
+// Android may create a new activity before it destroys a finishing old
+// one (Back on the root activity, then a quick reopen): upstream, the
+// second `initialize_android_context` then hit ndk-context's
+// `assert!(previous.is_none())` inside an `extern "C"` JNI function and
+// aborted the process, and the old activity's late `destroy` released
+// the new one's context and window manager.
+static CURRENT_ACTIVITY: Mutex<Option<GlobalRef>> = Mutex::new(None);
+
+fn daal_tao_log(msg: &[u8]) {
+  if let (Ok(tag), Ok(msg)) = (
+    CStr::from_bytes_with_nul(b"tao\0"),
+    CStr::from_bytes_with_nul(msg),
+  ) {
+    android_log(Level::Warn, tag, msg);
+  }
+}
+
 pub fn window_manager() -> std::cell::Ref<'static, Option<GlobalRef>> {
   WINDOW_MANAGER.0.borrow()
 }
@@ -217,37 +237,55 @@
   let activity = env.new_global_ref(jobject).unwrap();
   let vm = env.get_java_vm().unwrap();
   let env = vm.attach_current_thread_as_daemon().unwrap();
-  ndk_context::initialize_android_context(
-    vm.get_java_vm_pointer() as *mut _,
-    activity.as_obj().as_raw() as *mut _,
-  );
+  {
+    // Daal patch D-T2: an older activity not destroyed yet still holds the
+    // context; the new activity's replaces it (never the upstream assert).
+    let mut current = CURRENT_ACTIVITY
+      .lock()
+      .unwrap_or_else(|poisoned| poisoned.into_inner());
+    if current.is_some() {
+      ndk_context::release_android_context();
+      daal_tao_log(b"create before the older activity's destroy: context replaced\0");
+    }
+    ndk_context::initialize_android_context(
+      vm.get_java_vm_pointer() as *mut _,
+      activity.as_obj().as_raw() as *mut _,
+    );
+    *current = Some(activity.clone());
+  }
 
   let looper = ThreadLooper::for_thread().unwrap();
   setup(PACKAGE.get().unwrap(), env, &looper, activity);
 
-  let logpipe = {
-    let mut logpipe: [RawFd; 2] = Default::default();
-    libc::pipe(logpipe.as_mut_ptr());
-    libc::dup2(logpipe[1], libc::STDOUT_FILENO);
-    libc::dup2(logpipe[1], libc::STDERR_FILENO);
-
-    logpipe.map(|fd| unsafe { OwnedFd::from_raw_fd(fd) })
-  };
-  thread::spawn(move || {
-    let tag = CStr::from_bytes_with_nul(b"RustStdoutStderr\0").unwrap();
-    let file = File::from_raw_fd(logpipe[0].as_raw_fd());
-    let mut reader = BufReader::new(file);
-    let mut buffer = String::new();
-    loop {
-      buffer.clear();
-      if let Ok(len) = reader.read_line(&mut buffer) {
-        if len == 0 {
-          break;
-        } else if let Ok(msg) = CString::new(buffer.clone()) {
-          android_log(Level::Info, tag, &msg);
+  // Daal patch D-T1: create runs for every activity of the process, and a
+  // second redirect left the previous reader thread and its two pipe fds
+  // behind for good. Redirect stdout and stderr once per process.
+  static STDIO_TO_LOGCAT: std::sync::Once = std::sync::Once::new();
+  STDIO_TO_LOGCAT.call_once(|| {
+    let logpipe = {
+      let mut logpipe: [RawFd; 2] = Default::default();
+      libc::pipe(logpipe.as_mut_ptr());
+      libc::dup2(logpipe[1], libc::STDOUT_FILENO);
+      libc::dup2(logpipe[1], libc::STDERR_FILENO);
+
+      logpipe.map(|fd| unsafe { OwnedFd::from_raw_fd(fd) })
+    };
+    thread::spawn(move || {
+      let tag = CStr::from_bytes_with_nul(b"RustStdoutStderr\0").unwrap();
+      let file = File::from_raw_fd(logpipe[0].as_raw_fd());
+      let mut reader = BufReader::new(file);
+      let mut buffer = String::new();
+      loop {
+        buffer.clear();
+        if let Ok(len) = reader.read_line(&mut buffer) {
+          if len == 0 {
+            break;
+          } else if let Ok(msg) = CString::new(buffer.clone()) {
+            android_log(Level::Info, tag, &msg);
+          }
         }
       }
-    }
+    });
   });
 
   let looper_ready = Arc::new(Condvar::new());
@@ -317,10 +355,37 @@
   wake(Event::SaveInstanceState);
 }
 
-pub unsafe fn destroy(_: JNIEnv, _: JClass, _: JObject) {
+// Daal patch D-T2: tao-macros passes the JNI `this` (the activity being
+// destroyed) as the `JClass` argument. Every activity's destroy still
+// wakes `Destroy`, as upstream: that event is what removes the app's old
+// window, and the new activity's page is built only once it is gone
+// (reattach_ui in src-tauri waits for it). Only the current activity's
+// destroy releases the context and window manager; the late destroy of
+// an older activity (created-before-destroyed, see CURRENT_ACTIVITY)
+// leaves the new activity's alone. If IsSameObject fails, upstream
+// behaviour is kept. A destroy with no current activity (its own destroy
+// already ran) does nothing (upstream: ndk-context's assert, an abort).
+pub unsafe fn destroy(env: JNIEnv, activity: JClass, _: JObject) {
+  let mut current = CURRENT_ACTIVITY
+    .lock()
+    .unwrap_or_else(|poisoned| poisoned.into_inner());
+  let own = match current.as_ref() {
+    Some(cur) => env.is_same_object(cur.as_obj(), &activity).unwrap_or(true),
+    None => {
+      daal_tao_log(b"destroy with no current activity: ignored\0");
+      return;
+    }
+  };
+  if !own {
+    // The old window ends; the new activity's context is kept.
+    daal_tao_log(b"destroy of an older activity: its window ends, the current one kept\0");
+    wake(Event::Destroy);
+    return;
+  }
   wake(Event::Destroy);
   ndk_context::release_android_context();
   WINDOW_MANAGER.take();
+  *current = None;
 }
 
 pub unsafe fn memory(_: JNIEnv, _: JClass, _: JObject) {
```
