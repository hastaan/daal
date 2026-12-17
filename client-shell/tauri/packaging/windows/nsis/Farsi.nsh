; Persian (NSIS language "Farsi") strings for the Tauri 2.10.1 NSIS installer: all 27 keys of the
; bundler's English.nsh, written per docs/style/farsi.md (the bundler's own
; Persian set is not used: spec M4.5), then NSIS's own page strings (below).
; The app's name is written «دال» here, not ${PRODUCTNAME} (Latin "Daal").
; Owner review: spec §5 item 9.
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
LangString deleteAppData ${LANG_FARSI} "اطلاعات صفحهٔ برنامه هم پاک شود (راه‌ها و کلیدها می‌مانند)"

; Daal's own (hooks.nsh step 4b), as cli.busy.
LangString daalRelayBusy ${LANG_FARSI} "دال در حال راه‌اندازی رله است. بعد از تمام شدنش دوباره امتحان کنید."

; NSIS's own strings on the pages (its Farsi.nlf and the Modern UI's
; Farsi.nsh, both loaded by MUI_LANGUAGE before this file). The stock ones
; are formal, translated and show the app's name in Latin ($(^NameDA) is
; "Daal"), so every one a page shows is set again here; a later LangString
; replaces the earlier one. Only strings of pages the installer has (no
; license, components or reboot). Spec M4.5.
!pragma warning push
!pragma warning disable 6030 ; "LangString set multiple times": on purpose
LangString ^Name ${LANG_FARSI} "دال"
LangString ^NameDA ${LANG_FARSI} "دال"
LangString ^Branding ${LANG_FARSI} "دال"
LangString ^SetupCaption ${LANG_FARSI} "نصب دال"
LangString ^UninstallCaption ${LANG_FARSI} "حذف دال"
LangString ^BackBtn ${LANG_FARSI} "&برگشت"
LangString ^NextBtn ${LANG_FARSI} "&ادامه"
LangString ^InstallBtn ${LANG_FARSI} "&نصب"
LangString ^UninstallBtn ${LANG_FARSI} "&حذف"
LangString ^CancelBtn ${LANG_FARSI} "لغو"
LangString ^CloseBtn ${LANG_FARSI} "&بستن"
LangString ^BrowseBtn ${LANG_FARSI} "&انتخاب…"
LangString ^ShowDetailsBtn ${LANG_FARSI} "جزئیات"
LangString ^Completed ${LANG_FARSI} "تمام شد"
LangString MUI_TEXT_WELCOME_INFO_TITLE ${LANG_FARSI} "نصب دال"
LangString MUI_TEXT_WELCOME_INFO_TEXT ${LANG_FARSI} "دال روی این کامپیوتر نصب می‌شود."
LangString MUI_TEXT_DIRECTORY_TITLE ${LANG_FARSI} "محل نصب"
LangString MUI_TEXT_DIRECTORY_SUBTITLE ${LANG_FARSI} "دال کجا نصب شود؟"
LangString ^DirText ${LANG_FARSI} "دال در این پوشه نصب می‌شود."
LangString ^DirSubText ${LANG_FARSI} "پوشه"
LangString ^DirBrowseText ${LANG_FARSI} "پوشهٔ نصب دال را انتخاب کنید:"
LangString ^SpaceRequired ${LANG_FARSI} "فضای لازم: "
LangString ^SpaceAvailable ${LANG_FARSI} "فضای خالی: "
LangString MUI_TEXT_INSTALLING_TITLE ${LANG_FARSI} "در حال نصب"
LangString MUI_TEXT_INSTALLING_SUBTITLE ${LANG_FARSI} "لطفاً صبر کنید."
LangString MUI_TEXT_FINISH_TITLE ${LANG_FARSI} "نصب شد"
LangString MUI_TEXT_FINISH_SUBTITLE ${LANG_FARSI} "دال روی این کامپیوتر نصب شد."
LangString MUI_TEXT_ABORT_TITLE ${LANG_FARSI} "نصب نشد"
LangString MUI_TEXT_ABORT_SUBTITLE ${LANG_FARSI} "نصب نیمه‌کاره ماند."
LangString MUI_TEXT_FINISH_INFO_TITLE ${LANG_FARSI} "دال نصب شد"
LangString MUI_TEXT_FINISH_INFO_TEXT ${LANG_FARSI} "با «تمام» این پنجره بسته می‌شود."
LangString MUI_TEXT_FINISH_RUN ${LANG_FARSI} "&باز کردن دال"
LangString MUI_BUTTONTEXT_FINISH ${LANG_FARSI} "&تمام"
LangString MUI_UNTEXT_CONFIRM_TITLE ${LANG_FARSI} "حذف دال"
LangString MUI_UNTEXT_CONFIRM_SUBTITLE ${LANG_FARSI} "برنامهٔ دال از این کامپیوتر حذف می‌شود."
LangString ^UninstallingText ${LANG_FARSI} "فایل‌های برنامه از این پوشه پاک می‌شوند."
LangString ^UninstallingSubText ${LANG_FARSI} "پوشه:"
LangString MUI_UNTEXT_UNINSTALLING_TITLE ${LANG_FARSI} "در حال حذف"
LangString MUI_UNTEXT_UNINSTALLING_SUBTITLE ${LANG_FARSI} "لطفاً صبر کنید."
LangString MUI_UNTEXT_FINISH_TITLE ${LANG_FARSI} "حذف شد"
LangString MUI_UNTEXT_FINISH_SUBTITLE ${LANG_FARSI} "برنامهٔ دال حذف شد."
LangString MUI_UNTEXT_ABORT_TITLE ${LANG_FARSI} "حذف نشد"
LangString MUI_UNTEXT_ABORT_SUBTITLE ${LANG_FARSI} "حذف نیمه‌کاره ماند."
; The install details list ("جزئیات").
LangString ^OutputFolder ${LANG_FARSI} "پوشه: "
LangString ^CreateFolder ${LANG_FARSI} "ساخت پوشه: "
LangString ^Extract ${LANG_FARSI} "کپی فایل: "
LangString ^ErrorWriting ${LANG_FARSI} "فایل نوشته نشد: "
LangString ^RemoveFolder ${LANG_FARSI} "حذف پوشه: "
LangString ^CreateShortcut ${LANG_FARSI} "ساخت میان‌بر: "
LangString ^CreatedUninstaller ${LANG_FARSI} "برنامهٔ حذف ساخته شد: "
LangString ^Delete ${LANG_FARSI} "حذف فایل: "
LangString ^Skipped ${LANG_FARSI} "رد شد: "
LangString ^CopyDetails ${LANG_FARSI} "کپی جزئیات"
!pragma warning pop
