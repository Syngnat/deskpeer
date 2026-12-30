!include "FileFunc.nsh"
!include "WinMessages.nsh"

Var DeskPeerServiceWasRunning

; Put a new DeskPeer install in its own folder below the directory chosen
; on the directory page or with /D. Existing installs stay where they are,
; so upgrades and the app's updater keep their current layout.
; Collapse duplicated trailing \DeskPeer\DeskPeer segments (for example when
; NSIS's Browse dialog auto-appends \DeskPeer onto a folder already named
; DeskPeer) and sync the directory page edit control when collapsing.
!macro NormalizeDeskPeerInstallDir ID SYNC_UI
  Push $0
  Push $1
  Push $2
  Push $3
  StrCpy $3 "0"

trim_${ID}:
  StrCmp "$INSTDIR" "" done_${ID}
  StrCpy $0 "$INSTDIR" "" -1
  StrCmp $0 "\" trim_strip_${ID}
  StrCmp $0 " " trim_strip_${ID}
  Goto trim_done_${ID}
trim_strip_${ID}:
  StrCpy $INSTDIR "$INSTDIR" -1
  Goto trim_${ID}

trim_done_${ID}:
  StrCpy $0 "$INSTDIR" "" -1
  StrCmp $0 ":" append_${ID}

collapse_${ID}:
  IfFileExists "$INSTDIR\DeskPeer.exe" sync_${ID}
  ${GetFileName} "$INSTDIR" $0
  StrCmp $0 "DeskPeer" 0 append_${ID}
  ${GetParent} "$INSTDIR" $1
  StrCmp $1 "" sync_${ID}
  ${GetFileName} "$1" $2
  StrCmp $2 "DeskPeer" 0 sync_${ID}
  StrCpy $INSTDIR "$1"
  StrCpy $3 "1"
  Goto collapse_${ID}

append_${ID}:
  StrCpy $INSTDIR "$INSTDIR\DeskPeer"

sync_${ID}:
!if ${SYNC_UI} == 1
  StrCmp $3 "1" 0 done_${ID}
  FindWindow $0 "#32770" "" $HWNDPARENT
  StrCmp $0 0 done_${ID}
  GetDlgItem $1 $0 1019
  StrCmp $1 0 done_${ID}
  SendMessage $1 ${WM_SETTEXT} 0 "STR:$INSTDIR"
!endif

done_${ID}:
  Pop $3
  Pop $2
  Pop $1
  Pop $0
!macroend

!macro DeskPeerStrContains ID HAYSTACK NEEDLE OUT
  Push $R0
  Push $R1
  Push $R2
  Push $R3
  StrCpy ${OUT} "0"
  StrLen $R0 "${NEEDLE}"
  StrLen $R1 "${HAYSTACK}"
  StrCpy $R2 0
contains_loop_${ID}:
  IntCmp $R2 $R1 contains_done_${ID} 0 contains_done_${ID}
  StrCpy $R3 "${HAYSTACK}" $R0 $R2
  StrCmp $R3 "${NEEDLE}" contains_found_${ID}
  IntOp $R2 $R2 + 1
  Goto contains_loop_${ID}
contains_found_${ID}:
  StrCpy ${OUT} "1"
contains_done_${ID}:
  Pop $R3
  Pop $R2
  Pop $R1
  Pop $R0
!macroend

!macro StopDeskPeerProcesses ID
  Push $0
  Push $1
  Push $2
  Push $3
  StrCpy $DeskPeerServiceWasRunning "0"
  nsExec::ExecToStack 'sc.exe query DeskPeerService'
  Pop $0
  Pop $1
  StrCmp $0 "0" 0 svc_stopped_${ID}
  !insertmacro DeskPeerStrContains svc_chk_run_${ID} $1 RUNNING $2
  StrCmp $2 "1" 0 svc_chk_stopped_init_${ID}
  StrCpy $DeskPeerServiceWasRunning "1"
  Goto svc_do_stop_${ID}
svc_chk_stopped_init_${ID}:
  !insertmacro DeskPeerStrContains svc_chk_init_stop_${ID} $1 STOPPED $2
  StrCmp $2 "1" svc_stopped_${ID}
svc_do_stop_${ID}:
  nsExec::ExecToStack 'sc.exe stop DeskPeerService'
  Pop $0
  Pop $1
  StrCmp $0 "0" svc_wait_init_${ID} 0
  IfSilent svc_wait_init_${ID} 0
  IfFileExists "$INSTDIR\deskpeer-service.exe" 0 svc_wait_init_${ID}
  ExecShellWait "runas" "$INSTDIR\deskpeer-service.exe" "stop" SW_HIDE
svc_wait_init_${ID}:
  StrCpy $3 20
svc_wait_${ID}:
  nsExec::ExecToStack 'sc.exe query DeskPeerService'
  Pop $0
  Pop $1
  StrCmp $0 "0" 0 svc_stopped_${ID}
  !insertmacro DeskPeerStrContains svc_chk_stop_${ID} $1 STOPPED $2
  StrCmp $2 "1" svc_stopped_${ID}
  IntCmp $3 0 svc_stopped_${ID} svc_stopped_${ID} 0
  IntOp $3 $3 - 1
  Sleep 500
  Goto svc_wait_${ID}
svc_stopped_${ID}:
  nsExec::ExecToStack 'taskkill /F /T /IM DeskPeer.exe'
  Pop $0
  Pop $1
  nsExec::ExecToStack 'taskkill /F /T /IM deskpeer-agent.exe'
  Pop $0
  Pop $1
  Pop $3
  Pop $2
  Pop $1
  Pop $0
!macroend

!macro customInit
  !insertmacro NormalizeDeskPeerInstallDir init 0
  !insertmacro StopDeskPeerProcesses init
!macroend

Function .onVerifyInstDir
  !insertmacro NormalizeDeskPeerInstallDir verify 1
FunctionEnd

!macro customInstall
  CreateShortCut "$SMPROGRAMS\Uninstall DeskPeer.lnk" "$INSTDIR\Uninstall.exe"
  ; Remove retired standalone deskpeer-agent.exe on upgrade (now built into DeskPeer.exe --agent).
  Delete "$INSTDIR\deskpeer-agent.exe"
  ; Register $INSTDIR on user PATH (HKCU\Environment\Path) so cross-OS MCP
  ; configs using `deskpeer --mcp` work immediately without drive-letter paths.
  nsExec::ExecToStack '"$INSTDIR\DeskPeer.exe" --mcp-path-sync'
  Pop $0
  Pop $0
  ; Prefer GUI-subsystem deskpeer-service.exe setup-install (which applies the
  ; DeskPeer firewall rules via CREATE_NO_WINDOW without flashing console windows
  ; on Windows 11 Terminal); only fall back to raw netsh if setup-install cannot run.
  IfFileExists "$INSTDIR\deskpeer-service.exe" 0 fallback_service_start
  nsExec::ExecToStack '"$INSTDIR\deskpeer-service.exe" setup-install'
  Pop $0
  Pop $1
  StrCmp $0 "0" done_service_setup 0
  IfSilent fallback_service_start 0
  ClearErrors
  ExecShellWait "runas" "$INSTDIR\deskpeer-service.exe" "setup-install" SW_HIDE
  IfErrors fallback_service_start done_service_setup
fallback_service_start:
  nsExec::ExecToStack 'netsh advfirewall firewall delete rule name="DeskPeer"'
  Pop $0
  Pop $0
  nsExec::ExecToStack 'netsh advfirewall firewall add rule name="DeskPeer" dir=in action=allow program="$INSTDIR\DeskPeer.exe" enable=yes profile=any'
  Pop $0
  Pop $0
  nsExec::ExecToStack 'netsh advfirewall firewall delete rule name="DeskPeer Agent"'
  Pop $0
  Pop $0
  StrCmp $DeskPeerServiceWasRunning "1" 0 done_service_setup
  nsExec::ExecToStack 'sc.exe start DeskPeerService'
  Pop $0
  Pop $0
done_service_setup:
!macroend

!macro customUnInstall
  !insertmacro StopDeskPeerProcesses uninstall
  IfFileExists "$INSTDIR\DeskPeer.exe" 0 done_path_remove
  nsExec::ExecToStack '"$INSTDIR\DeskPeer.exe" --mcp-path-remove'
  Pop $0
  Pop $0
done_path_remove:
  ; Prefer GUI-subsystem deskpeer-service.exe setup-uninstall (which cleans up
  ; DeskPeer firewall rules via CREATE_NO_WINDOW without flashing console windows).
  IfFileExists "$INSTDIR\deskpeer-service.exe" 0 fallback_service_uninstall
  nsExec::ExecToStack '"$INSTDIR\deskpeer-service.exe" setup-uninstall'
  Pop $0
  Pop $1
  StrCmp $0 "0" done_service_uninstall 0
  IfSilent fallback_service_uninstall 0
  ClearErrors
  ExecShellWait "runas" "$INSTDIR\deskpeer-service.exe" "setup-uninstall" SW_HIDE
  IfErrors fallback_service_uninstall done_service_uninstall
fallback_service_uninstall:
  nsExec::ExecToStack 'netsh advfirewall firewall delete rule name="DeskPeer"'
  Pop $0
  Pop $0
  nsExec::ExecToStack 'netsh advfirewall firewall delete rule name="DeskPeer Agent"'
  Pop $0
  Pop $0
  nsExec::ExecToStack 'sc.exe delete DeskPeerService'
  Pop $0
  Pop $0
  IfFileExists "$INSTDIR\deskpeer-service.exe" 0 done_service_uninstall
  nsExec::ExecToStack '"$INSTDIR\deskpeer-service.exe" vdd-uninstall'
  Pop $0
  Pop $0
done_service_uninstall:
  Delete "$SMPROGRAMS\Uninstall DeskPeer.lnk"
!macroend
