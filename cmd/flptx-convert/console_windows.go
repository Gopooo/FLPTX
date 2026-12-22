package main

import (
	"bufio"
	"fmt"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

var kernel32 = windows.NewLazySystemDLL("kernel32.dll")

// setupConsole has the console show accents.
func setupConsole() { kernel32.NewProc("SetConsoleOutputCP").Call(65001) }

// pause keeps the window that Windows opened for a dropped file, which would close with the result in it.
func pause() {
	var ids [4]uint32
	if n, _, _ := kernel32.NewProc("GetConsoleProcessList").Call(uintptr(unsafe.Pointer(&ids[0])), 4); n != 1 || !onScreen() {
		return // from a terminal or a script
	}
	fmt.Print("\nPress Enter to close.")
	bufio.NewReader(os.Stdin).ReadString('\n')
}
