!include "nsDialogs.nsh"
!include "LogicLib.nsh"

LangString MTE_TASKS_TITLE ${LANG_SIMPCHINESE} "选择附加任务"
LangString MTE_TASKS_SUBTITLE ${LANG_SIMPCHINESE} "您希望安装程序在安装 MTE 时执行哪些附加任务？"
LangString MTE_TASKS_INTRO ${LANG_SIMPCHINESE} "选择您希望执行的附加任务，然后单击“安装”继续。"
LangString MTE_TASK_ADD_PATH ${LANG_SIMPCHINESE} "将 mte 命令添加到 PATH"
LangString MTE_TASK_CONTEXT_MENU ${LANG_SIMPCHINESE} "添加“通过 MTE 打开”到资源管理器右键菜单"
LangString MTE_TASK_FILE_ASSOC ${LANG_SIMPCHINESE} "将 MTE 注册为常见文本和代码文件的编辑器"
LangString MTE_TASK_FILE_ASSOC_HINT ${LANG_SIMPCHINESE} "提示：勾选后会向系统注册常见文件扩展名，可能导致 Windows 重新询问部分文件的打开方式。"

LangString MTE_TASKS_TITLE ${LANG_ENGLISH} "Select Additional Tasks"
LangString MTE_TASKS_SUBTITLE ${LANG_ENGLISH} "Which additional tasks should be performed while installing MTE?"
LangString MTE_TASKS_INTRO ${LANG_ENGLISH} "Select the additional tasks you would like Setup to perform, then click Install."
LangString MTE_TASK_ADD_PATH ${LANG_ENGLISH} "Add mte command to PATH"
LangString MTE_TASK_CONTEXT_MENU ${LANG_ENGLISH} "Add 'Open with MTE' to Explorer context menu"
LangString MTE_TASK_FILE_ASSOC ${LANG_ENGLISH} "Register MTE as an editor for supported file types"
LangString MTE_TASK_FILE_ASSOC_HINT ${LANG_ENGLISH} "Note: Registering file types may cause Windows to ask again how to open some existing files."

Var MteTasksDialog
Var MtePathCheckbox
Var MteContextMenuCheckbox
Var MteFileAssocCheckbox
Var MteInstallAddToPath
Var MteInstallContextMenu
Var MteInstallFileAssociations

Function MteSyncTaskChoices
  Pop $0
  ${NSD_GetState} $MtePathCheckbox $MteInstallAddToPath
  ${NSD_GetState} $MteContextMenuCheckbox $MteInstallContextMenu
  ${NSD_GetState} $MteFileAssocCheckbox $MteInstallFileAssociations
FunctionEnd

!macro customInit
  StrCpy $MteInstallAddToPath "${BST_CHECKED}"
  StrCpy $MteInstallContextMenu "${BST_CHECKED}"
  StrCpy $MteInstallFileAssociations "${BST_UNCHECKED}"
!macroend

!macro customPage
  !insertmacro MUI_HEADER_TEXT "$(MTE_TASKS_TITLE)" "$(MTE_TASKS_SUBTITLE)"
  nsDialogs::Create 1018
  Pop $MteTasksDialog
  ${If} $MteTasksDialog == error
    Abort
  ${EndIf}

  ${NSD_CreateLabel} 0 0 100% 20u "$(MTE_TASKS_INTRO)"
  Pop $0

  ${NSD_CreateCheckbox} 0 26u 100% 14u "$(MTE_TASK_ADD_PATH)"
  Pop $MtePathCheckbox
  ${NSD_SetState} $MtePathCheckbox $MteInstallAddToPath
  ${NSD_OnClick} $MtePathCheckbox MteSyncTaskChoices

  ${NSD_CreateCheckbox} 0 46u 100% 14u "$(MTE_TASK_CONTEXT_MENU)"
  Pop $MteContextMenuCheckbox
  ${NSD_SetState} $MteContextMenuCheckbox $MteInstallContextMenu
  ${NSD_OnClick} $MteContextMenuCheckbox MteSyncTaskChoices

  ${NSD_CreateCheckbox} 0 66u 100% 14u "$(MTE_TASK_FILE_ASSOC)"
  Pop $MteFileAssocCheckbox
  ${NSD_SetState} $MteFileAssocCheckbox $MteInstallFileAssociations
  ${NSD_OnClick} $MteFileAssocCheckbox MteSyncTaskChoices

  ${NSD_CreateLabel} 12u 82u 286u 26u "$(MTE_TASK_FILE_ASSOC_HINT)"
  Pop $0

  nsDialogs::Show
!macroend

!macro customPageLeave
  ${NSD_GetState} $MtePathCheckbox $MteInstallAddToPath
  ${NSD_GetState} $MteContextMenuCheckbox $MteInstallContextMenu
  ${NSD_GetState} $MteFileAssocCheckbox $MteInstallFileAssociations
!macroend

!macro customShouldRegisterFileAssociations skipLabel
  StrCmp $MteInstallFileAssociations "${BST_CHECKED}" 0 ${skipLabel}
!macroend

!macro customInstall
  ${If} $MteInstallAddToPath == ${BST_CHECKED}
    ExecWait '"$INSTDIR\MTE.exe" --mte-install-path'
  ${EndIf}
  ${If} $MteInstallContextMenu == ${BST_CHECKED}
    ExecWait '"$INSTDIR\MTE.exe" --mte-install-context-menu'
  ${EndIf}
!macroend

!macro customUnInstall
  ExecWait '"$INSTDIR\MTE.exe" --mte-uninstall-path'
  ExecWait '"$INSTDIR\MTE.exe" --mte-uninstall-context-menu'
!macroend
