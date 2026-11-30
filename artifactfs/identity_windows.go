package artifactfs

import (
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

func fileIdentity(f *os.File) string {
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(windows.Handle(f.Fd()), &info); err != nil {
		return ""
	}
	if (info.FileIndexHigh == 0 && info.FileIndexLow == 0) || info.CreationTime == (windows.Filetime{}) {
		return ""
	}
	return fmt.Sprintf("%x:%x:%x:%x:%x", info.VolumeSerialNumber, info.FileIndexHigh, info.FileIndexLow, info.CreationTime.HighDateTime, info.CreationTime.LowDateTime)
}
