//go:build windows
package wpd

import (
	"fmt"

	"github.com/tobwithu/gowpd"
)

type Object = gowpd.Object
type Device = gowpd.Device

func Init() error {
	return gowpd.Init()
}

func Destroy() {
	gowpd.Destroy()
}

func GetDeviceCount() int {
	return gowpd.GetDeviceCount()
}

func ChooseDevice(id int) (*Device, error) {
	return gowpd.ChooseDevice(id)
}

func ListDirectory(d *Device, path string) ([]*Object, error) {
	return nil, fmt.Errorf("ListDirectory not implemented on Windows")
}

