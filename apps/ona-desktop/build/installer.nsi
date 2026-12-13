; Ona for Windows' installer (docs/ona-desktop.md, phase 6), built by
; build/release.sh with NSIS: makensis -DVERSION=0.1.0 -DDIST=/full/path/to/dist
;
; For you alone, without administrator rights: Ona goes in
; %LOCALAPPDATA%\Programs\Ona, with a Start menu shortcut and an entry in
; Settings' installed apps. Your mail and keys stay in %LOCALAPPDATA%\Ona,
; which uninstalling keeps unless you say otherwise.

Unicode true
!include "MUI2.nsh"
!include "LogicLib.nsh"
!include "StrFunc.nsh"
${UnStrStr}

!ifndef VERSION
  !error "makensis -DVERSION=x.y.z"
!endif
!ifndef DIST
  !define DIST "dist"
!endif

!define UNINSTALL_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\Ona"
; Wails' notifications: Ona's app ID, and the activator it names
!define AUMID_KEY "Software\Classes\AppUserModelId\Ona"
!define GOTOAST_CLSID "{0F82E845-CB89-4039-BDBF-67CA33254C76}"

Name "Ona"
OutFile "${DIST}/Ona-${VERSION}-setup.exe"
InstallDir "$LOCALAPPDATA\Programs\Ona"
RequestExecutionLevel user
SetCompressor /SOLID lzma
BrandingText "Ona ${VERSION}"

VIProductVersion "${VERSION}.0"
VIAddVersionKey "ProductName" "Ona"
VIAddVersionKey "ProductVersion" "${VERSION}"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "FileDescription" "Ona's installer"
VIAddVersionKey "CompanyName" "galetaire"
VIAddVersionKey "LegalCopyright" "Copyright (c) 2026 galetaire, MIT License"

!define MUI_ICON "${DIST}/ona.ico"
!define MUI_UNICON "${DIST}/ona.ico"
!define MUI_ABORTWARNING
!define MUI_FINISHPAGE_RUN "$INSTDIR\Ona.exe"
!define MUI_FINISHPAGE_RUN_TEXT "Open Ona"

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"

; A running Ona is asked to quit (Ona.exe -quit), so its file can be
; replaced; then the file is tried until it can be written
!macro QuitOna
  ${If} ${FileExists} "$INSTDIR\Ona.exe"
    ExecWait '"$INSTDIR\Ona.exe" -quit'
    StrCpy $1 0
    ${Do}
      ClearErrors
      FileOpen $0 "$INSTDIR\Ona.exe" a
      ${IfNot} ${Errors}
        FileClose $0
        ${Break}
      ${EndIf}
      IntOp $1 $1 + 1
      ${If} $1 > 20
        MessageBox MB_RETRYCANCEL|MB_ICONEXCLAMATION "Ona is still running. Quit it from its icon in the tray, then try again." /SD IDCANCEL IDRETRY +2
        Abort
        StrCpy $1 0
      ${EndIf}
      Sleep 250
    ${Loop}
  ${EndIf}
!macroend

Function .onInit
  ; Ona shows its pages in Microsoft's WebView2, which Windows 11 has
  ReadRegStr $0 HKLM "SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}" "pv"
  ${If} $0 == ""
    ReadRegStr $0 HKCU "Software\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}" "pv"
  ${EndIf}
  ${If} $0 == ""
  ${OrIf} $0 == "0.0.0.0"
    MessageBox MB_YESNO|MB_ICONEXCLAMATION "Ona needs Microsoft's WebView2 Runtime, which this PC doesn't have.$\n$\nOpen Microsoft's page to get it? Install it, then run this installer again." /SD IDNO IDNO +2
    ExecShell "open" "https://developer.microsoft.com/microsoft-edge/webview2/"
    Abort
  ${EndIf}
FunctionEnd

Section "Ona"
  SetOutPath "$INSTDIR"
  !insertmacro QuitOna
  File "${DIST}/Ona.exe"
  WriteUninstaller "$INSTDIR\Uninstall Ona.exe"

  CreateShortCut "$SMPROGRAMS\Ona.lnk" "$INSTDIR\Ona.exe" "" "$INSTDIR\Ona.exe" 0

  ; A start-with-Windows value from an older place now starts this copy
  ReadRegStr $0 HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "Ona"
  ${If} $0 != ""
    WriteRegStr HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "Ona" '"$INSTDIR\Ona.exe" -tray'
  ${EndIf}

  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayName" "Ona"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "Publisher" "galetaire"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "URLInfoAbout" "https://github.com/galetaire/ona"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayIcon" '"$INSTDIR\Ona.exe",0'
  WriteRegStr HKCU "${UNINSTALL_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "UninstallString" '"$INSTDIR\Uninstall Ona.exe"'
  WriteRegStr HKCU "${UNINSTALL_KEY}" "QuietUninstallString" '"$INSTDIR\Uninstall Ona.exe" /S'
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoRepair" 1
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "EstimatedSize" 21000

  ; Windows keeps the shortcut's icon cached (the taskbar button shows it),
  ; so a new icon in Ona.exe wouldn't show until that cache was rebuilt:
  ; SHCNE_ASSOCCHANGED (0x08000000) with SHCNF_FLUSH (0x1000) asks for it now
  System::Call 'shell32::SHChangeNotify(i 0x08000000, i 0x1000, p 0, p 0)'
SectionEnd

Section "Uninstall"
  !insertmacro QuitOna
  Delete "$INSTDIR\Ona.exe"
  Delete "$INSTDIR\Uninstall Ona.exe"
  RMDir "$INSTDIR"
  Delete "$SMPROGRAMS\Ona.lnk"

  DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "Ona"
  ; Notifications: Ona's app ID and its activator
  ReadRegStr $0 HKCU "${AUMID_KEY}" "CustomActivator"
  ${If} $0 != ""
    DeleteRegKey HKCU "Software\Classes\CLSID\$0"
  ${EndIf}
  DeleteRegKey HKCU "${AUMID_KEY}"
  ; go-toast's own activator, when it's this Ona's (other apps share its ID)
  ReadRegStr $0 HKCU "Software\Classes\CLSID\${GOTOAST_CLSID}\LocalServer32" ""
  ${UnStrStr} $1 $0 "$INSTDIR\Ona.exe"
  ${If} $1 != ""
    DeleteRegKey HKCU "Software\Classes\CLSID\${GOTOAST_CLSID}"
  ${EndIf}
  DeleteRegKey HKCU "${UNINSTALL_KEY}"

  MessageBox MB_YESNO|MB_ICONQUESTION|MB_DEFBUTTON2 "Also delete Ona's data on this computer?$\n$\nThat's your mail as Ona keeps it here, its settings and, if you keep your secret key in Ona, that key. Mail on your relay isn't touched. Keep a copy of your secret key first." /SD IDNO IDNO +2
  RMDir /r "$LOCALAPPDATA\Ona"
SectionEnd
