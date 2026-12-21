package main

// Hooks register themselves (hooks.WamRegister in their package's init) and are
// compiled in by importing their package here. Admins switch them on and off in
// Settings → Hooks. To add one, create its package and add a line below.
import (
	_ "github.com/taronaeo/whatsapp-multiplexer/internal/hooks/moderation"
	_ "github.com/taronaeo/whatsapp-multiplexer/internal/hooks/rejectcalls"
	_ "github.com/taronaeo/whatsapp-multiplexer/internal/hooks/summary"
	_ "github.com/taronaeo/whatsapp-multiplexer/internal/hooks/translate"
)
