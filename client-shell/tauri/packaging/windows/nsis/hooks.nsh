; Daal installer hooks for the Tauri 2.10.1 NSIS template.
; specs/desktop-packaging-v1.md M4.6. FIRST VERSION.
;
; Both hooks run before the template's own CheckIfAppIsRunning, which
; would otherwise offer to kill a running Daal outright. A killed Daal
; leaves the Windows proxy setting pointing at a port nobody serves (every
; browser fails), and a kill during publisher work strands paid servers.
;
; What this version does, when an earlier install is there
; ($INSTDIR\daal-desktop.exe exists):
;   1. If Daal is running: show the template's own "close it first"
;      message ($(appRunning), no new string) and stop. Nothing is killed.
;      TODO(M1.3): once `daal-desktop --quit` exists (instance lock and
;      control channel), ask it to quit instead, wait up to 10 s, then
;      kill; on exit code 9 (busy, publisher work in flight) keep this
;      message and stop. Until then `--quit` would start a second Daal.
;   2. Run `daal-desktop.exe --restore-proxy`: puts the proxy setting
;      back if a crash left it pointing at Daal (a no-op otherwise).
;   3. Uninstall only, not an update, and only after step 2 succeeded:
;      delete the restore-at-logon RunOnce value (it points into
;      $INSTDIR, which is about to go) and the Task Manager startup
;      state. The template itself deletes the Run value "Daal".
;
; Registry names are the frozen identities (spec D5): RunOnce value
; "DaalProxyRestore", Run value "${PRODUCTNAME}" = "Daal".

!macro DAAL_STOP_AND_RESTORE
  ${If} ${FileExists} "$INSTDIR\${MAINBINARYNAME}.exe"
    nsis_tauri_utils::FindProcessCurrentUser "${MAINBINARYNAME}.exe"
    Pop $R0
    ${If} $R0 = 0
      nsis_tauri_utils::StrReplace "$(appRunning)" "{{product_name}}" "${PRODUCTNAME}"
      Pop $R1
      IfSilent +2
        MessageBox MB_ICONEXCLAMATION|MB_OK "$R1"
      Abort "$R1"
    ${EndIf}
    ClearErrors
    ExecWait '"$INSTDIR\${MAINBINARYNAME}.exe" --restore-proxy' $R2
    ${If} ${Errors}
      StrCpy $R2 1
    ${EndIf}
  ${Else}
    StrCpy $R2 1
  ${EndIf}
!macroend

!macro NSIS_HOOK_PREINSTALL
  !insertmacro DAAL_STOP_AND_RESTORE
!macroend

!macro NSIS_HOOK_PREUNINSTALL
  !insertmacro DAAL_STOP_AND_RESTORE
  ; $R2 = 0: --restore-proxy ran and finished cleanly.
  ${If} $UpdateMode <> 1
  ${AndIf} $R2 = 0
    DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\RunOnce" "DaalProxyRestore"
    DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run" "${PRODUCTNAME}"
  ${EndIf}
!macroend
