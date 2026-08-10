//go:build !windows

package service

import (
	"fmt"
	"os"
	"reflect"
)

func destinationFileIdentity(_ *os.File, info os.FileInfo) (string, error) {
	value := reflect.Indirect(reflect.ValueOf(info.Sys()))
	if value.IsValid() {
		device, deviceOK := destinationIdentityField(value, "Dev")
		inode, inodeOK := destinationIdentityField(value, "Ino")
		if deviceOK && inodeOK {
			return fmt.Sprintf("%d:%d", device, inode), nil
		}
	}
	return fmt.Sprintf("%s:%d", info.Name(), info.ModTime().UnixNano()), nil
}

func destinationIdentityField(value reflect.Value, name string) (uint64, bool) {
	field := value.FieldByName(name)
	if !field.IsValid() {
		return 0, false
	}
	switch field.Kind() {
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return field.Uint(), true
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return uint64(field.Int()), true
	default:
		return 0, false
	}
}
