; English strings for the Tauri 2.10.1 NSIS installer: the 27 keys of the
; bundler's own English.nsh (CLI 2.10.1), shortened to plain words, then
; NSIS's own page strings (below). deleteAppData says what the uninstall box
; really deletes: the page's data in %APPDATA% and
; %LOCALAPPDATA%\org.daal.desktop (WebView2), never the routes, keys and
; operator database in %APPDATA%\daal (spec M4.6, §5 item 7).
LangString addOrReinstall ${LANG_ENGLISH} "Reinstall"
LangString alreadyInstalled ${LANG_ENGLISH} "Already installed"
LangString alreadyInstalledLong ${LANG_ENGLISH} "${PRODUCTNAME} ${VERSION} is already installed. Choose what to do, then click Next."
LangString appRunning ${LANG_ENGLISH} "{{product_name}} is still open. Close it, then try again."
LangString appRunningOkKill ${LANG_ENGLISH} "{{product_name}} is still open.$\nClick OK to close it."
LangString chooseMaintenanceOption ${LANG_ENGLISH} "What do you want to do?"
LangString choowHowToInstall ${LANG_ENGLISH} "Choose how to install ${PRODUCTNAME}."
LangString createDesktop ${LANG_ENGLISH} "Desktop shortcut"
LangString dontUninstall ${LANG_ENGLISH} "Do not uninstall"
LangString dontUninstallDowngrade ${LANG_ENGLISH} "Do not uninstall (an older version installs only after the current one is uninstalled)"
LangString failedToKillApp ${LANG_ENGLISH} "Could not close {{product_name}}. Close it yourself, then try again."
LangString installingWebview2 ${LANG_ENGLISH} "Installing WebView2..."
LangString newerVersionInstalled ${LANG_ENGLISH} "A newer version of ${PRODUCTNAME} is installed. Installing an older one is not recommended; if you need to, uninstall the current one first. Choose what to do, then click Next."
LangString older ${LANG_ENGLISH} "older"
LangString olderOrUnknownVersionInstalled ${LANG_ENGLISH} "An $R4 version of ${PRODUCTNAME} is installed. Uninstalling it first is recommended. Choose what to do, then click Next."
LangString silentDowngrades ${LANG_ENGLISH} "An older version cannot be installed silently. Run the installer without /S.$\n"
LangString unableToUninstall ${LANG_ENGLISH} "Could not uninstall."
LangString uninstallApp ${LANG_ENGLISH} "Uninstall ${PRODUCTNAME}"
LangString uninstallBeforeInstalling ${LANG_ENGLISH} "Uninstall before installing"
LangString unknown ${LANG_ENGLISH} "unknown"
LangString webview2AbortError ${LANG_ENGLISH} "WebView2 was not installed, and the app cannot run without it. Run the installer again."
LangString webview2DownloadError ${LANG_ENGLISH} "WebView2 was not downloaded: $0"
LangString webview2DownloadSuccess ${LANG_ENGLISH} "WebView2 downloaded"
LangString webview2Downloading ${LANG_ENGLISH} "Downloading WebView2..."
LangString webview2InstallError ${LANG_ENGLISH} "WebView2 was not installed (code $1)"
LangString webview2InstallSuccess ${LANG_ENGLISH} "WebView2 installed"
LangString deleteAppData ${LANG_ENGLISH} "Also clear the app's page data (routes and keys stay)"

; Daal's own (hooks.nsh step 4b): only the windowless publisher helper
; daal-deploy.exe is left running, so there is no Daal to close. Same words
; as the command line's busy answer (cli.busy).
LangString daalRelayBusy ${LANG_ENGLISH} "Daal is setting up a relay. Try again when it ends."

; NSIS's own strings on the pages (its English.nlf and the Modern UI's
; English.nsh, both loaded by MUI_LANGUAGE before this file): shorter, and
; no footer "Nullsoft Install System". A later LangString replaces the
; earlier one. Only strings of pages the installer has (no license,
; components or reboot). Spec M4.5.
!pragma warning push
!pragma warning disable 6030 ; "LangString set multiple times": on purpose
LangString ^Branding ${LANG_ENGLISH} "${PRODUCTNAME}"
LangString MUI_TEXT_WELCOME_INFO_TITLE ${LANG_ENGLISH} "Install ${PRODUCTNAME}"
LangString MUI_TEXT_WELCOME_INFO_TEXT ${LANG_ENGLISH} "Setup will install ${PRODUCTNAME} on this computer."
LangString MUI_TEXT_DIRECTORY_TITLE ${LANG_ENGLISH} "Install location"
LangString MUI_TEXT_DIRECTORY_SUBTITLE ${LANG_ENGLISH} "Where should ${PRODUCTNAME} be installed?"
LangString ^DirText ${LANG_ENGLISH} "${PRODUCTNAME} will be installed in this folder."
LangString ^DirSubText ${LANG_ENGLISH} "Folder"
LangString ^DirBrowseText ${LANG_ENGLISH} "Choose a folder for ${PRODUCTNAME}:"
LangString MUI_TEXT_INSTALLING_TITLE ${LANG_ENGLISH} "Installing"
LangString MUI_TEXT_INSTALLING_SUBTITLE ${LANG_ENGLISH} "Please wait."
LangString MUI_TEXT_FINISH_TITLE ${LANG_ENGLISH} "Installed"
LangString MUI_TEXT_FINISH_SUBTITLE ${LANG_ENGLISH} "${PRODUCTNAME} is installed on this computer."
LangString MUI_TEXT_ABORT_TITLE ${LANG_ENGLISH} "Not installed"
LangString MUI_TEXT_ABORT_SUBTITLE ${LANG_ENGLISH} "Setup stopped before it finished."
LangString MUI_TEXT_FINISH_INFO_TITLE ${LANG_ENGLISH} "${PRODUCTNAME} is installed"
LangString MUI_TEXT_FINISH_INFO_TEXT ${LANG_ENGLISH} "Click Finish to close this window."
LangString MUI_TEXT_FINISH_RUN ${LANG_ENGLISH} "&Open ${PRODUCTNAME}"
LangString MUI_UNTEXT_CONFIRM_TITLE ${LANG_ENGLISH} "Uninstall ${PRODUCTNAME}"
LangString MUI_UNTEXT_CONFIRM_SUBTITLE ${LANG_ENGLISH} "Remove the ${PRODUCTNAME} program from this computer."
LangString ^UninstallingText ${LANG_ENGLISH} "The program's files will be removed from this folder."
LangString ^UninstallingSubText ${LANG_ENGLISH} "Folder:"
LangString MUI_UNTEXT_UNINSTALLING_TITLE ${LANG_ENGLISH} "Uninstalling"
LangString MUI_UNTEXT_UNINSTALLING_SUBTITLE ${LANG_ENGLISH} "Please wait."
LangString MUI_UNTEXT_FINISH_TITLE ${LANG_ENGLISH} "Uninstalled"
LangString MUI_UNTEXT_FINISH_SUBTITLE ${LANG_ENGLISH} "The ${PRODUCTNAME} program was removed."
LangString MUI_UNTEXT_ABORT_TITLE ${LANG_ENGLISH} "Not uninstalled"
LangString MUI_UNTEXT_ABORT_SUBTITLE ${LANG_ENGLISH} "Uninstall stopped before it finished."
!pragma warning pop
