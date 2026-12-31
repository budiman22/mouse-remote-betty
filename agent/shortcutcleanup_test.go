package main

import (
	"reflect"
	"testing"
)

func TestOldShortcutNames(t *testing.T) {
	names := []string{
		"Mouse Remote Betty v4.4.lnk",
		"Mouse Remote Betty v4.6.lnk",
		"Mouse Remote Betty v4.8.lnk", // versi ini, dipertahankan
		"Mouse Remote Betty.lnk",      // tanpa versi: bukan urusan kita
		"UFI - UFS ToolBox.lnk",
		"Mouse Remote Betty v4.7.txt", // bukan shortcut
		"mouse remote betty v4.5.LNK", // huruf kecil/besar campur
	}
	got := oldShortcutNames(names, "Mouse Remote Betty v4.8.lnk")
	want := []string{
		"Mouse Remote Betty v4.4.lnk",
		"Mouse Remote Betty v4.6.lnk",
		"mouse remote betty v4.5.LNK",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("oldShortcutNames = %v, mau %v", got, want)
	}
}

func TestIsOldShortcutNameKeepCaseInsensitive(t *testing.T) {
	if isOldShortcutName("MOUSE REMOTE BETTY V4.8.LNK", "Mouse Remote Betty v4.8.lnk") {
		t.Error("shortcut versi ini sendiri tidak boleh dihapus")
	}
}
