Unicode true
Name "Q3"
RequestExecutionLevel user
InstallDir "$LOCALAPPDATA\Programs\Q3"
OutFile "..\..\bin\Q3-Setup.exe"
Icon "q3.ico"
UninstallIcon "q3.ico"
ShowInstDetails show
Page instfiles
UninstPage uninstConfirm
UninstPage instfiles
Section
  SetOutPath "$INSTDIR"
  File "..\..\bin\q3.exe"
  File "..\..\bin\q3-desktop.exe"
  File "..\..\bin\llm-provider.exe"
  File "..\..\bin\cdp-q-driver.exe"
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  CreateShortcut "$SMPROGRAMS\Q3.lnk" "$INSTDIR\q3-desktop.exe"
  WriteRegStr HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\Snowmerak.Q3" "DisplayName" "Q3"
  WriteRegStr HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\Snowmerak.Q3" "DisplayIcon" "$INSTDIR\q3-desktop.exe"
  WriteRegStr HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\Snowmerak.Q3" "UninstallString" '"$INSTDIR\Uninstall.exe"'
SectionEnd
Section "Uninstall"
  ReadRegStr $0 HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "Snowmerak.Q3"
  StrCmp $0 '"$INSTDIR\q3-desktop.exe" --start-hidden' 0 +2
  DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "Snowmerak.Q3"
  Delete "$SMPROGRAMS\Q3.lnk"
  Delete "$INSTDIR\q3.exe"
  Delete "$INSTDIR\q3-desktop.exe"
  Delete "$INSTDIR\llm-provider.exe"
  Delete "$INSTDIR\cdp-q-driver.exe"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"
  DeleteRegKey HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\Snowmerak.Q3"
SectionEnd
