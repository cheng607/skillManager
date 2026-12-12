; SkillM 安装包定义（NSIS 3）
;
;   makensis -INPUTCHARSET UTF8 -DVERSION=0.3.0 tools\win\installer.nsi
;   → bin\SkillM-Setup-0.3.0.exe
;
; 安装到 %LOCALAPPDATA%\Programs\SkillM，按用户安装，不需要管理员权限。
; 产物只有一个 exe，没有需要配对的第二个二进制，所以安装过程就是「复制一个文件
; + 建快捷方式 + 登记卸载信息」。

Unicode true
!include "MUI2.nsh"
!include "FileFunc.nsh"

!ifndef VERSION
  !define VERSION "0.3.0"
!endif

!define APP        "SkillM"
!define EXE        "SkillM.exe"
!define PUBLISHER  "SkillM"
!define REG_APP    "Software\SkillM"
!define REG_UNINST "Software\Microsoft\Windows\CurrentVersion\Uninstall\SkillM"

Name "${APP}"
OutFile "..\..\bin\${APP}-Setup-${VERSION}.exe"
InstallDir "$LOCALAPPDATA\Programs\${APP}"
InstallDirRegKey HKCU "${REG_APP}" "InstallDir"
RequestExecutionLevel user
SetCompressor /SOLID lzma
BrandingText "${APP} ${VERSION}"

VIProductVersion "${VERSION}.0"
VIAddVersionKey /LANG=2052 "ProductName"     "${APP}"
VIAddVersionKey /LANG=2052 "ProductVersion"  "${VERSION}"
VIAddVersionKey /LANG=2052 "FileVersion"     "${VERSION}"
VIAddVersionKey /LANG=2052 "FileDescription" "${APP} 安装程序 · skill 仓库管理器"
VIAddVersionKey /LANG=2052 "CompanyName"     "${PUBLISHER}"
VIAddVersionKey /LANG=2052 "LegalCopyright"  "保留所有权利"

!define MUI_ICON   "..\..\build\appicon.ico"
!define MUI_UNICON "..\..\build\appicon.ico"
!define MUI_ABORTWARNING
!define MUI_ABORTWARNING_TEXT "确定要退出 ${APP} 安装吗？"

!define MUI_WELCOMEPAGE_TITLE "安装 ${APP} ${VERSION}"
!define MUI_WELCOMEPAGE_TEXT "即将把 ${APP} 安装到你的电脑。$\r$\n$\r$\n${APP} 是 skill 仓库管理器：skill 只存一份，各工具通过链接共用。$\r$\n$\r$\n安装按当前用户进行，不需要管理员权限。下一步可以修改安装目录，并选择是否创建桌面快捷方式。"

!define MUI_DIRECTORYPAGE_TEXT_TOP "选择一个安装目录。默认装在当前用户的应用目录下，不需要管理员权限；也可以改成任意你有写权限的位置。"

!define MUI_FINISHPAGE_TEXT "SkillM 已安装到本机。$\r$\n$\r$\n卸载：设置 → 应用 → SkillM，或安装目录下的 uninstall.exe。"
!define MUI_FINISHPAGE_RUN "$INSTDIR\${EXE}"
!define MUI_FINISHPAGE_RUN_TEXT "立即启动 ${APP}"

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_COMPONENTS
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH

!define MUI_UNCONFIRMPAGE_TEXT_TOP "将删除程序目录与快捷方式。\r\n\r\n仓库内容与 %LOCALAPPDATA%\skillm 下的配置不会被删除。"
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "SimpChinese"

; 程序正在运行时无法覆盖 exe。先探测一次可写性，避免装到一半失败。
Function .onInit
  SetShellVarContext current
  IfFileExists "$INSTDIR\${EXE}" 0 check_done
  ClearErrors
  FileOpen $0 "$INSTDIR\${EXE}" a
  IfErrors 0 writable
    MessageBox MB_ICONSTOP|MB_OK "${APP} 正在运行，请先退出后再安装。" /SD IDOK
    Abort
  writable:
    FileClose $0
  check_done:
FunctionEnd

Section "SkillM 主程序" SecCore
  SectionIn RO
  SetOutPath "$INSTDIR"
  File "..\..\bin\${EXE}"
  WriteUninstaller "$INSTDIR\uninstall.exe"

  WriteRegStr HKCU "${REG_APP}" "InstallDir" "$INSTDIR"

  WriteRegStr   HKCU "${REG_UNINST}" "DisplayName"     "${APP}"
  WriteRegStr   HKCU "${REG_UNINST}" "DisplayVersion"  "${VERSION}"
  WriteRegStr   HKCU "${REG_UNINST}" "Publisher"       "${PUBLISHER}"
  WriteRegStr   HKCU "${REG_UNINST}" "DisplayIcon"     "$INSTDIR\${EXE}"
  WriteRegStr   HKCU "${REG_UNINST}" "InstallLocation" "$INSTDIR"
  WriteRegStr   HKCU "${REG_UNINST}" "UninstallString" '"$INSTDIR\uninstall.exe"'
  WriteRegStr   HKCU "${REG_UNINST}" "QuietUninstallString" '"$INSTDIR\uninstall.exe" /S'
  WriteRegDWORD HKCU "${REG_UNINST}" "NoModify" 1
  WriteRegDWORD HKCU "${REG_UNINST}" "NoRepair" 1

  ${GetSize} "$INSTDIR" "/S=0K" $0 $1 $2
  IntFmt $0 "0x%08X" $0
  WriteRegDWORD HKCU "${REG_UNINST}" "EstimatedSize" "$0"
SectionEnd

Section "开始菜单快捷方式" SecStartMenu
  CreateDirectory "$SMPROGRAMS\${APP}"
  CreateShortCut "$SMPROGRAMS\${APP}\${APP}.lnk" "$INSTDIR\${EXE}" "" "$INSTDIR\${EXE}" 0
  CreateShortCut "$SMPROGRAMS\${APP}\卸载 ${APP}.lnk" "$INSTDIR\uninstall.exe"
SectionEnd

Section "桌面快捷方式" SecDesktop
  CreateShortCut "$DESKTOP\${APP}.lnk" "$INSTDIR\${EXE}" "" "$INSTDIR\${EXE}" 0
SectionEnd

!insertmacro MUI_FUNCTION_DESCRIPTION_BEGIN
  !insertmacro MUI_DESCRIPTION_TEXT ${SecCore}     "SkillM 主程序。引擎与界面都在这个 exe 里，没有需要额外安装的组件。"
  !insertmacro MUI_DESCRIPTION_TEXT ${SecStartMenu} "在开始菜单创建程序与卸载入口。"
  !insertmacro MUI_DESCRIPTION_TEXT ${SecDesktop}   "在桌面创建快捷方式。"
!insertmacro MUI_FUNCTION_DESCRIPTION_END

; 卸载程序在独立进程里跑，$DESKTOP/$SMPROGRAMS 要重新指明按用户。
Function un.onInit
  SetShellVarContext current
FunctionEnd

Section "Uninstall"
  Delete "$INSTDIR\${EXE}"
  Delete "$INSTDIR\uninstall.exe"
  Delete "$INSTDIR\SkillM.log"
  RMDir /r "$INSTDIR"

  Delete "$SMPROGRAMS\${APP}\${APP}.lnk"
  Delete "$SMPROGRAMS\${APP}\卸载 ${APP}.lnk"
  RMDir  "$SMPROGRAMS\${APP}"
  Delete "$DESKTOP\${APP}.lnk"

  DeleteRegKey HKCU "${REG_UNINST}"
  DeleteRegKey HKCU "${REG_APP}"
SectionEnd
