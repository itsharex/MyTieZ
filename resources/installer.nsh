!include "LogicLib.nsh"
!include "nsDialogs.nsh"

LangString MYTIEZ_UNPAGE_TITLE ${LANG_SIMPCHINESE} "卸载选项"
LangString MYTIEZ_UNPAGE_TITLE ${LANG_TRADCHINESE} "解除安裝選項"
LangString MYTIEZ_UNPAGE_TITLE ${LANG_ENGLISH} "Uninstall Options"

LangString MYTIEZ_DELETE_DATA_CHECK ${LANG_SIMPCHINESE} "同时删除 MyTieZ 的数据"
LangString MYTIEZ_DELETE_DATA_CHECK ${LANG_TRADCHINESE} "同時刪除 MyTieZ 的資料"
LangString MYTIEZ_DELETE_DATA_CHECK ${LANG_ENGLISH} "Also remove MyTieZ data"

Var MyTieZRemoveData
Var MyTieZRemoveDataBox

!macro customUnPage
  IfFileExists "$LOCALAPPDATA\MyTieZ\*.*" +2 0
    Abort
  !insertmacro MUI_HEADER_TEXT "$(MYTIEZ_UNPAGE_TITLE)" ""
  nsDialogs::Create 1018
  Pop $0
  ${If} $0 == error
    Abort
  ${EndIf}
  ${NSD_CreateCheckbox} 0 8u 100% 14u "$(MYTIEZ_DELETE_DATA_CHECK)"
  Pop $MyTieZRemoveDataBox
  ${If} $MyTieZRemoveData == ${BST_CHECKED}
    ${NSD_Check} $MyTieZRemoveDataBox
  ${EndIf}
  nsDialogs::Show
!macroend

!macro customUnPageLeave
  ${NSD_GetState} $MyTieZRemoveDataBox $MyTieZRemoveData
!macroend

!macro customUnInstall
  ${If} $MyTieZRemoveData == ${BST_CHECKED}
    RMDir /r "$LOCALAPPDATA\MyTieZ"
  ${EndIf}
!macroend
