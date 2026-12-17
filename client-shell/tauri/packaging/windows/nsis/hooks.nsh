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
;   4b. The publisher helper `daal-deploy.exe` (beside the exe) can outlive
;      a killed or crashed Daal, possibly while renting a server. Wait up
;      to 10 s for it to end; still running: show $(daalRelayBusy) ("Daal
;      is setting up a relay", not $(appRunning): there is no Daal window
;      left to close) and stop. Never kill it (that strands a paid server), and never
;      go on (its image is locked: the update's File would fail, the
;      uninstaller's Delete would leave the folder). After step 4, so the
;      proxy setting is back whatever happens.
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
    ; 4b. A publisher helper still running: wait up to 20 x 0.5 s, then stop.
    StrCpy $R3 0
    ${Do}
      nsis_tauri_utils::FindProcessCurrentUser "daal-deploy.exe"
      Pop $R0
      ${If} $R0 <> 0
      ${OrIf} $R3 >= 20
        ${Break}
      ${EndIf}
      Sleep 500
      IntOp $R3 $R3 + 1
    ${Loop}
    ${If} $R0 = 0
      ; Not $(appRunning): Daal itself is gone by now and the helper has no
      ; window, so there is nothing to close.
      StrCpy $R1 "$(daalRelayBusy)"
      IfSilent +2
        MessageBox MB_ICONEXCLAMATION|MB_OK "$R1"
      Abort "$R1"
    ${EndIf}
  ${EndIf}
!macroend

!macro NSIS_HOOK_PREINSTALL
  ; An update or a reinstall: the new exe restores at its first start
  ; too, so a step 4 that did not finish does not stop the install.
  !insertmacro DAAL_STOP_AND_RESTORE
  !insertmacro DAAL_ASSOC_GUARD sbp
  !insertmacro DAAL_ASSOC_GUARD sbpx
  !insertmacro DAAL_STATUS_LINE ${SW_HIDE}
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
  ; An update too: the template's APP_UNASSOCIATE comes next.
  !insertmacro DAAL_UNASSOC_GUARD sbp
  !insertmacro DAAL_UNASSOC_GUARD sbpx
!macroend

; The uninstaller's icon: Daal's (the installer's, bundle.windows.nsis.
; installerIcon), not NSIS's. The template sets only MUI_ICON; hooks.nsh is
; included before its first page, where MUI reads MUI_UNICON.
!define MUI_UNICON "${__FILEDIR__}/../../../src-tauri/icons/icon.ico"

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
  !insertmacro DAAL_ASSOC_BACKUP sbp
  !insertmacro DAAL_ASSOC_BACKUP sbpx
  !insertmacro UPDATEFILEASSOC
  !insertmacro DAAL_STATUS_LINE ${SW_SHOW}
!macroend

; The install page's status line (control 1006 above the progress bar),
; hidden while Section Install runs. Near its end the template calls
; FileFunc's ${GetSize}, which writes "Size:141 Kb  Files:1  Folders:2" there
; in English whatever the language (a fixed string, no LangString). Only
; when there is a window: in a silent install $HWNDPARENT is 0 and
; FindWindow would search other programs' windows.
!macro DAAL_STATUS_LINE SHOW
  ${If} $HWNDPARENT <> 0
    Push $R0
    FindWindow $R0 "#32770" "" $HWNDPARENT
    ${If} $R0 <> 0
      GetDlgItem $R0 $R0 1006
      ShowWindow $R0 ${SHOW}
    ${EndIf}
    Pop $R0
  ${EndIf}
!macroend

Function .onInstFailed
  !insertmacro DAAL_DELETE_WEBVIEW2_TEMP
  ; The reason the install stopped (an Abort's text) is on that line.
  !insertmacro DAAL_STATUS_LINE ${SW_SHOW}
FunctionEnd

; ---- File associations (.sbp, .sbpx -> Daal.File) -------------------------
; The bundler's FileAssociation.nsh (APP_ASSOCIATE) copies the type's
; current class to "Daal.File_backup" before it writes Daal.File, and its
; APP_UNASSOCIATE writes the backup back and deletes only the Daal.File
; class. So a reinstall backs up Daal.File itself as "the previous class",
; an uninstall after another program took the type puts the class from
; before Daal back over that program's, and an uninstall leaves HKCU\Software\Classes\.sbp with (default) =
; Daal.File or "" and the backup value, and Explorer's own record of the
; type (FileExts) still naming Daal.File. The two extensions are the ones in
; tauri.windows.conf.json bundle.fileAssociations (verify-windows checks
; both lists agree).

; The class that was there before Daal, for the template's backup value.
; PREINSTALL only reads it: an install can still stop between this hook
; and APP_ASSOCIATE (the "still open" box, a locked file), and then the
; type must still open Daal. When the type already points at Daal.File (a
; reinstall, an upgrade) the class before Daal is the backup value, unless
; that is Daal.File too (an older installer backed up its own class).
!macro DAAL_ASSOC_GUARD EXT
  Var /GLOBAL DaalPrevClass_${EXT}
  ReadRegStr $DaalPrevClass_${EXT} SHCTX "Software\Classes\.${EXT}" ""
  ${If} $DaalPrevClass_${EXT} == "Daal.File"
    ReadRegStr $DaalPrevClass_${EXT} SHCTX "Software\Classes\.${EXT}" "Daal.File_backup"
    ${If} $DaalPrevClass_${EXT} == "Daal.File"
      StrCpy $DaalPrevClass_${EXT} ""
    ${EndIf}
  ${EndIf}
!macroend

; POSTINSTALL, after APP_ASSOCIATE (which backed up the type's class as it
; was at that moment, Daal.File on a reinstall): the class from before Daal.
!macro DAAL_ASSOC_BACKUP EXT
  WriteRegStr SHCTX "Software\Classes\.${EXT}" "Daal.File_backup" $DaalPrevClass_${EXT}
!macroend

; PREUNINSTALL, both an uninstall and an update: the template's
; APP_UNASSOCIATE writes the backup into the type's (default) without
; looking. When another program has taken the type since Daal was
; installed ((default) is its class now, or empty), that would put back
; the class from before Daal over it. So the backup becomes the type's
; current class, and APP_UNASSOCIATE writes back what is already there.
!macro DAAL_UNASSOC_GUARD EXT
  ReadRegStr $R0 SHCTX "Software\Classes\.${EXT}" ""
  ${If} $R0 != "Daal.File"
    WriteRegStr SHCTX "Software\Classes\.${EXT}" "Daal.File_backup" $R0
  ${EndIf}
!macroend

; Deletes ROOT\KEY when it has no subkeys and no values. (DeleteRegKey
; /ifempty looks at subkeys only, so the values are checked here; a key
; whose only value is a string default is kept.)
!macro DAAL_DELETE_KEY_IF_EMPTY ROOT KEY
  EnumRegValue $R6 ${ROOT} "${KEY}" 0
  ${If} $R6 == ""
    ClearErrors
    ReadRegStr $R6 ${ROOT} "${KEY}" ""
    ${If} ${Errors}
      DeleteRegKey /ifempty ${ROOT} "${KEY}"
    ${EndIf}
  ${EndIf}
!macroend

; After APP_UNASSOCIATE, a real uninstall: remove what is Daal's and
; nothing else. The type's (default) goes only when it is Daal.File or
; empty (another program's class stays: the one there before Daal, or the
; one that took the type since, DAAL_UNASSOC_GUARD); keys
; go only when nothing is left in them.
!macro DAAL_UNASSOCIATE EXT
  !define /redef DAAL_FE "Software\Microsoft\Windows\CurrentVersion\Explorer\FileExts\.${EXT}"
  ReadRegStr $R0 SHCTX "Software\Classes\.${EXT}" ""
  DeleteRegValue SHCTX "Software\Classes\.${EXT}" "Daal.File_backup"
  ${If} $R0 == "Daal.File"
  ${OrIf} $R0 == ""
    DeleteRegValue SHCTX "Software\Classes\.${EXT}" ""
  ${EndIf}
  !insertmacro DAAL_DELETE_KEY_IF_EMPTY SHCTX "Software\Classes\.${EXT}"
  ; Explorer: OpenWithProgids lists classes, OpenWithList exe names
  ; ("a" = "daal-desktop.exe", in the order of MRUList = "ab..."), UserChoice
  ; the one the person picked.
  DeleteRegValue HKCU "${DAAL_FE}\OpenWithProgids" "Daal.File"
  !insertmacro DAAL_DELETE_KEY_IF_EMPTY HKCU "${DAAL_FE}\OpenWithProgids"
  StrCpy $R1 0
  ${Do}
    ClearErrors
    EnumRegValue $R2 HKCU "${DAAL_FE}\OpenWithList" $R1
    ${If} ${Errors}
    ${OrIf} $R2 == ""
      ${Break}
    ${EndIf}
    ReadRegStr $R3 HKCU "${DAAL_FE}\OpenWithList" $R2
    StrCpy $R4 0
    ${If} $R2 != "MRUList"
      ${If} $R3 == "${MAINBINARYNAME}.exe"
      ${OrIf} $R3 == "Daal.File"
        StrCpy $R4 1
      ${EndIf}
    ${EndIf}
    ${If} $R4 = 1
      DeleteRegValue HKCU "${DAAL_FE}\OpenWithList" $R2
      ; Drop its letter from MRUList. The next value now has index $R1.
      ClearErrors
      ReadRegStr $R3 HKCU "${DAAL_FE}\OpenWithList" "MRUList"
      ${IfNot} ${Errors}
        StrCpy $R4 ""
        StrCpy $R5 0
        ${Do}
          StrCpy $R6 $R3 1 $R5
          ${If} $R6 == ""
            ${Break}
          ${EndIf}
          ${If} $R6 != $R2
            StrCpy $R4 "$R4$R6"
          ${EndIf}
          IntOp $R5 $R5 + 1
        ${Loop}
        ${If} $R4 == ""
          DeleteRegValue HKCU "${DAAL_FE}\OpenWithList" "MRUList"
        ${Else}
          WriteRegStr HKCU "${DAAL_FE}\OpenWithList" "MRUList" $R4
        ${EndIf}
      ${EndIf}
    ${Else}
      IntOp $R1 $R1 + 1
    ${EndIf}
  ${Loop}
  !insertmacro DAAL_DELETE_KEY_IF_EMPTY HKCU "${DAAL_FE}\OpenWithList"
  ReadRegStr $R0 HKCU "${DAAL_FE}\UserChoice" "ProgId"
  ${If} $R0 == "Daal.File"
    DeleteRegKey HKCU "${DAAL_FE}\UserChoice"
  ${EndIf}
  ; Newer Windows 11 builds may also keep the choice in UserChoiceLatest
  ; (its ProgId as a value, or in a ProgId subkey). Build 26300 in the VM
  ; did not write one (2026-12-17); removed only when it names Daal.File.
  ReadRegStr $R0 HKCU "${DAAL_FE}\UserChoiceLatest" "ProgId"
  ReadRegStr $R1 HKCU "${DAAL_FE}\UserChoiceLatest\ProgId" "ProgId"
  ${If} $R0 == "Daal.File"
  ${OrIf} $R1 == "Daal.File"
    DeleteRegKey HKCU "${DAAL_FE}\UserChoiceLatest"
  ${EndIf}
  !insertmacro DAAL_DELETE_KEY_IF_EMPTY HKCU "${DAAL_FE}"
  ; Windows' "new app can open this type" note, named after Daal's class
  ; (seen in the VM: "Daal.File_.sbp" = 0 after the Open with dialog).
  DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\ApplicationAssociationToasts" "Daal.File_.${EXT}"
  !undef DAAL_FE
!macroend

; A real uninstall, not an update (an update installs again right after,
; and the new installer re-associates and reads the install folder from
; Software\Daal\Daal): the association traces above, Explorer's
; "Open with" entry for the exe, and the template's own key
; HKCU\Software\Daal\Daal (the install folder and "Installer Language"),
; which the template deletes only when the "page data" box is ticked. Daal
; itself keeps nothing under Software\Daal.
!macro NSIS_HOOK_POSTUNINSTALL
  ${If} $UpdateMode <> 1
    !insertmacro DAAL_UNASSOCIATE sbp
    !insertmacro DAAL_UNASSOCIATE sbpx
    DeleteRegKey SHCTX "Software\Classes\Applications\${MAINBINARYNAME}.exe"
    !insertmacro UPDATEFILEASSOC
    DeleteRegKey HKCU "${MANUPRODUCTKEY}"
    !insertmacro DAAL_DELETE_KEY_IF_EMPTY HKCU "${MANUKEY}"
  ${EndIf}
!macroend

; ---- The uninstaller's confirm page, right to left -----------------------
; in-container.sh nsis-installers points the page's SHOW function here (one
; line of the bundler's script); this runs the template's own
; un.ConfirmShow (it adds the "page data" box) first. Persian only:
;  - the folder box: in a right-to-left line the path showed as
;    "\C:\Users\..." (a backslash at the end of the run moves to its
;    start); left-to-right marks around it keep the path in one piece.
;    Display only: the uninstaller never reads it back.
;  - the "page data" box: the template means to create it mirrored, but
;    passes the style as the string "0 | 0x00400000", which reaches
;    CreateWindowEx as 0, so the box sits left of its label. Put it on the
;    right, the label right-aligned and read right to left.
Function un.DaalConfirmShow
  Call un.ConfirmShow
  ${If} $(^RTL) = 1
    Push $R0
    Push $R1
    Push $R2
    FindWindow $R0 "#32770" "" $HWNDPARENT
    GetDlgItem $R1 $R0 1000
    SendMessage $R1 ${WM_SETTEXT} 0 "STR:${U+200E}$INSTDIR${U+200E}"
    FindWindow $R1 "Button" "" $R0
    ${If} $R1 <> 0
      System::Call "user32::GetWindowLongW(p R1, i -20) i .R2"
      IntOp $R0 $R2 & 0x00400000 ; WS_EX_LAYOUTRTL: already mirrored
      ${If} $R0 = 0
        IntOp $R2 $R2 | 0x00003000 ; WS_EX_RTLREADING | WS_EX_RIGHT
        System::Call "user32::SetWindowLongW(p R1, i -20, i R2)"
        System::Call "user32::GetWindowLongW(p R1, i -16) i .R2"
        IntOp $R2 $R2 | 0x00000220 ; BS_LEFTTEXT (box on the right) | BS_RIGHT
        System::Call "user32::SetWindowLongW(p R1, i -16, i R2)"
        System::Call "user32::InvalidateRect(p R1, p 0, i 1)"
      ${EndIf}
    ${EndIf}
    Pop $R2
    Pop $R1
    Pop $R0
  ${EndIf}
FunctionEnd
