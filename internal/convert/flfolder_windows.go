package convert

import "golang.org/x/sys/windows/registry"

// flUserData is the folder FL Studio keeps the user's files in, when it is not the usual one.
func flUserData() string {
	k, err := registry.OpenKey(registry.CURRENT_USER, `SOFTWARE\Image-Line\Shared\Paths`, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	d, _, err := k.GetStringValue("Shared data")
	if err != nil {
		return ""
	}
	return d
}
