; Persian (NSIS language "Farsi") strings for the Tauri 2.10.1 NSIS installer, all 27 keys of the
; bundler's English.nsh, written per docs/style/farsi.md (the bundler's own
; Persian set is not used: spec M4.5). The app's name is written «دال»
; here, not ${PRODUCTNAME} (Latin "Daal"). Owner review: spec §5 item 9.
; NSIS 3.08 (the build image) names the language "Farsi" (LANG_FARSI); it has
; no "Persian". The bundler takes any NSIS language with a custom file.
LangString addOrReinstall ${LANG_FARSI} "نصب دوباره"
LangString alreadyInstalled ${LANG_FARSI} "دال از قبل نصب است"
LangString alreadyInstalledLong ${LANG_FARSI} "دال ${VERSION} از قبل نصب است. کاری را که می‌خواهید انتخاب کنید و ادامه دهید."
LangString appRunning ${LANG_FARSI} "دال هنوز باز است. اول آن را ببندید، بعد دوباره امتحان کنید."
LangString appRunningOkKill ${LANG_FARSI} "دال هنوز باز است.$\nبسته شود؟"
LangString chooseMaintenanceOption ${LANG_FARSI} "چه کاری انجام شود؟"
LangString choowHowToInstall ${LANG_FARSI} "دال چطور نصب شود؟"
LangString createDesktop ${LANG_FARSI} "میان‌بر روی دسکتاپ"
LangString dontUninstall ${LANG_FARSI} "حذف نشود"
LangString dontUninstallDowngrade ${LANG_FARSI} "حذف نشود (نسخهٔ قدیمی‌تر را فقط بعد از حذف نسخهٔ فعلی می‌شود نصب کرد)"
LangString failedToKillApp ${LANG_FARSI} "دال بسته نشد. اول خودتان آن را ببندید، بعد دوباره امتحان کنید."
LangString installingWebview2 ${LANG_FARSI} "در حال نصب WebView2…"
LangString newerVersionInstalled ${LANG_FARSI} "نسخهٔ تازه‌تری از دال نصب است. نصب نسخهٔ قدیمی‌تر توصیه نمی‌شود؛ اگر لازم است، اول نسخهٔ فعلی را حذف کنید. کاری را که می‌خواهید انتخاب کنید و ادامه دهید."
LangString older ${LANG_FARSI} "قدیمی‌تر"
LangString olderOrUnknownVersionInstalled ${LANG_FARSI} "نسخهٔ $R4 دال روی این کامپیوتر نصب است. بهتر است پیش از نصب، آن را حذف کنید. کاری را که می‌خواهید انتخاب کنید و ادامه دهید."
LangString silentDowngrades ${LANG_FARSI} "نسخهٔ قدیمی‌تر را نمی‌شود بی‌صدا نصب کرد. نصب‌کننده را معمولی اجرا کنید.$\n"
LangString unableToUninstall ${LANG_FARSI} "حذف نشد."
LangString uninstallApp ${LANG_FARSI} "حذف دال"
LangString uninstallBeforeInstalling ${LANG_FARSI} "اول نسخهٔ فعلی حذف شود"
LangString unknown ${LANG_FARSI} "نامشخص"
LangString webview2AbortError ${LANG_FARSI} "WebView2 نصب نشد و دال بدون آن باز نمی‌شود. نصب‌کننده را دوباره اجرا کنید."
LangString webview2DownloadError ${LANG_FARSI} "WebView2 دانلود نشد: $0"
LangString webview2DownloadSuccess ${LANG_FARSI} "WebView2 دانلود شد"
LangString webview2Downloading ${LANG_FARSI} "در حال دانلود WebView2…"
LangString webview2InstallError ${LANG_FARSI} "WebView2 نصب نشد (کد $1)"
LangString webview2InstallSuccess ${LANG_FARSI} "WebView2 نصب شد"
LangString deleteAppData ${LANG_FARSI} "اطلاعات صفحهٔ برنامه هم پاک شود (مسیرها و کلیدها می‌مانند)"
