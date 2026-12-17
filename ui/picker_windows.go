package ui

import (
	"fmt"
	"runtime"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	ofnHideReadOnly  = 0x4
	ofnNoChangeDir   = 0x8
	ofnFileMustExist = 0x1000
)

type openFileName struct {
	size          uint32
	owner         uintptr
	instance      uintptr
	filter        *uint16
	customFilter  *uint16
	maxCustFilter uint32
	filterIndex   uint32
	file          *uint16
	maxFile       uint32
	fileTitle     *uint16
	maxFileTitle  uint32
	initialDir    *uint16
	title         *uint16
	flags         uint32
	fileOffset    uint16
	fileExtension uint16
	defExt        *uint16
	custData      uintptr
	hook          uintptr
	templateName  *uint16
	reserved      uintptr
	reservedInt   uint32
	flagsEx       uint32
}

func chooseFile() (string, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	comdlg32 := windows.NewLazySystemDLL("comdlg32.dll")
	filter := utf16.Encode([]rune("Password exports\x00*.json;*.csv\x00All files\x00*.*\x00\x00"))
	title := utf16.Encode([]rune("Choose an export file\x00"))
	buf := make([]uint16, 4096)

	ofn := openFileName{
		filter:  &filter[0],
		file:    &buf[0],
		maxFile: uint32(len(buf)),
		title:   &title[0],
		flags:   ofnHideReadOnly | ofnNoChangeDir | ofnFileMustExist,
	}
	ofn.size = uint32(unsafe.Sizeof(ofn))

	if ok, _, _ := comdlg32.NewProc("GetOpenFileNameW").Call(uintptr(unsafe.Pointer(&ofn))); ok != 0 {
		return windows.UTF16ToString(buf), nil
	}

	if code, _, _ := comdlg32.NewProc("CommDlgExtendedError").Call(); code != 0 {
		return "", fmt.Errorf("Couldn't open the file picker (error %#x), type the path instead.", code)
	}

	return "", nil
}
