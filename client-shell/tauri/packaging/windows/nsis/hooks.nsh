; Daal installer hooks for the Tauri 2.10.1 NSIS template.
; specs/desktop-packaging-v1.md M4.6.
;
; Both hooks run before the template's own CheckIfAppIsRunning, which
; would otherwise offer to kill a running Daal outright. A killed Daal
; leaves the Windows proxy setting pointing at a port nobody serves (every
; browser fails), and a kill during publisher work strands paid servers.
; Close only hides Daal to the tray (M1.1) and it starts at login, so on
; most PCs it is running when an update or an uninstall starts.
;
; What it does, when an earlier install is there
; ($INSTDIR\daal-desktop.exe exists):
;   1. If Daal is running: `daal-desktop.exe --quit` asks it to quit. It
;      puts the system proxy back first and answers only then.
;      Exit 9 = busy (publisher work in flight): show the template's own
;      $(appRunning) message (no new string) and stop. Never kill then.
;      Exit 0 = it quit (or none ran); 1 = no answer: go on.
;   2. Wait up to 10 s for daal-desktop.exe to end.
;   3. Still running: kill it (this user's process only).
;   4. `daal-desktop.exe --restore-proxy`: puts the proxy setting back if a
;      crash or the kill left it pointing at Daal. Exit 0 means nothing of
;      Daal's is left set; anything else means it may be.
;   5. Uninstall only, not an update ($UpdateMode, /UPDATE): on exit 0
;      delete the restore-at-logon RunOnce value (it points into
;      $INSTDIR, which is about to go), the Task Manager startup state
;      and the shell prefs file
;      (%APPDATA%\daal\desktop-shell.json: its "already seeded" flag would
;      keep start at login off after a reinstall). On any other exit stop with the
;      template's $(unableToUninstall): the exe and that RunOnce value are
;      then still there to put the setting back at the next logon or
;      start, and the next uninstall tries again. The template itself
;      deletes the Run value "Daal".
;
; When the installer's reinstall page removes the installed Daal first (its
; default choice for an upgrade or a downgrade), it runs the OLD
; uninstaller with /UPDATE /P (tools/release/desktop/in-container.sh
; nsis-installers changes that one line of the bundler's script), so step 5
; and the template's own removals (Run value, shortcuts and pins, app data)
; are skipped: the start-at-login choice, StartupApproved and the prefs file
; survive. Only a real uninstall (Settings -> Apps, or uninstall.exe) does 5.
;
; Registry names are the frozen identities (spec D5): RunOnce value
; "DaalProxyRestore", Run value "${PRODUCTNAME}" = "Daal".
;
; Out: $R2 = the exit code of step 4 (1 when it did not run).

!macro DAAL_STOP_AND_RESTORE
  StrCpy $R2 1
  ${If} ${FileExists} "$INSTDIR\${MAINBINARYNAME}.exe"
    nsis_tauri_utils::FindProcessCurrentUser "${MAINBINARYNAME}.exe"
    Pop $R0
    ${If} $R0 = 0
      ; 1. Ask it to quit.
      ClearErrors
      ExecWait '"$INSTDIR\${MAINBINARYNAME}.exe" --quit' $R0
      ${If} ${Errors}
        StrCpy $R0 1
      ${EndIf}
      ${If} $R0 = 9
        nsis_tauri_utils::StrReplace "$(appRunning)" "{{product_name}}" "${PRODUCTNAME}"
        Pop $R1
        IfSilent +2
          MessageBox MB_ICONEXCLAMATION|MB_OK "$R1"
        Abort "$R1"
      ${EndIf}
      ; 2. Wait for it to end: up to 20 x 0.5 s.
      StrCpy $R3 0
      ${Do}
        nsis_tauri_utils::FindProcessCurrentUser "${MAINBINARYNAME}.exe"
        Pop $R0
        ${If} $R0 <> 0
        ${OrIf} $R3 >= 20
          ${Break}
        ${EndIf}
        Sleep 500
        IntOp $R3 $R3 + 1
      ${Loop}
      ; 3. Still running (no answer, or it hangs): kill it.
      ${If} $R0 = 0
        nsis_tauri_utils::KillProcessCurrentUser "${MAINBINARYNAME}.exe"
        Pop $R0
        Sleep 500
      ${EndIf}
    ${EndIf}
    ; 4. Put back a proxy setting left pointing at Daal.
    ClearErrors
    ExecWait '"$INSTDIR\${MAINBINARYNAME}.exe" --restore-proxy' $R2
    ${If} ${Errors}
      StrCpy $R2 1
    ${EndIf}
  ${EndIf}
!macroend

!macro NSIS_HOOK_PREINSTALL
  ; An update or a reinstall: the new exe restores at its first start
  ; too, so a step 4 that did not finish does not stop the install.
  !insertmacro DAAL_STOP_AND_RESTORE
!macroend

!macro NSIS_HOOK_PREUNINSTALL
  !insertmacro DAAL_STOP_AND_RESTORE
  ${If} $UpdateMode <> 1
    ${If} $R2 = 0
    ${OrIfNot} ${FileExists} "$INSTDIR\${MAINBINARYNAME}.exe"
      ; Nothing of Daal's is left set (or no exe is left to restore it).
      DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\RunOnce" "DaalProxyRestore"
      DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run" "${PRODUCTNAME}"
      ; The shell's small prefs file (spec D16): without it a later
      ; install starts like a first one, start at login ON (D12). Routes,
      ; keys and the operator database in the same folder stay.
      Delete "$APPDATA\daal\desktop-shell.json"
    ${Else}
      ; The setting may still point at Daal: keep the exe and the
      ; restore-at-logon entry, and stop.
      IfSilent +2
        MessageBox MB_ICONEXCLAMATION|MB_OK "$(unableToUninstall)"
      Abort "$(unableToUninstall)"
    ${EndIf}
  ${EndIf}
!macroend

; The template's Section WebView2 copies the WebView2 installer to $TEMP
; (the Standalone one in the full installer is about 295 MB, the
; bootstrapper in the small one about 2 MB), runs it, and never deletes
; it. Family PCs are short of disk space, so both go after the install,
; and after a failed one (Section WebView2's Abort ends the install before
; Section Install, so only .onInstFailed sees that path; the template has
; no .onInstFailed of its own).
!macro DAAL_DELETE_WEBVIEW2_TEMP
  Delete "$TEMP\MicrosoftEdgeWebView2RuntimeInstaller.exe"
  Delete "$TEMP\MicrosoftEdgeWebview2Setup.exe"
!macroend

!macro NSIS_HOOK_POSTINSTALL
  !insertmacro DAAL_DELETE_WEBVIEW2_TEMP
!macroend

Function .onInstFailed
  !insertmacro DAAL_DELETE_WEBVIEW2_TEMP
FunctionEnd
