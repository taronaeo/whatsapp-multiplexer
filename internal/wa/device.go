package wa

import (
	"go.mau.fi/whatsmeow/proto/waCompanionReg"
	"go.mau.fi/whatsmeow/store"
	"google.golang.org/protobuf/proto"
)

var wamPlatforms = map[string]waCompanionReg.DeviceProps_PlatformType{
	"desktop":        waCompanionReg.DeviceProps_DESKTOP,
	"chrome":         waCompanionReg.DeviceProps_CHROME,
	"firefox":        waCompanionReg.DeviceProps_FIREFOX,
	"safari":         waCompanionReg.DeviceProps_SAFARI,
	"edge":           waCompanionReg.DeviceProps_EDGE,
	"ipad":           waCompanionReg.DeviceProps_IPAD,
	"android_tablet": waCompanionReg.DeviceProps_ANDROID_TABLET,
}

// WamSetDeviceInfo sets the name and device type the phone shows under
// "Linked devices". WhatsApp reads it only when linking, so it applies to the
// next link. Call before WamNew.
func WamSetDeviceInfo(name, platform string) {
	if name != "" {
		store.DeviceProps.Os = proto.String(name)
	}
	if p, ok := wamPlatforms[platform]; ok {
		store.DeviceProps.PlatformType = p.Enum()
	}
}
