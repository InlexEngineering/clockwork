package main

// installResult says what selfInstall did, for the first page the user sees.
type installResult int

const (
	installNone    installResult = iota // nothing to do, or not supported here
	installFresh                        // copied in and made shortcuts for the first time
	installUpdated                      // replaced an older installed copy
	installFailed                       // tried and failed (details are in the log)
)

// installMessage is the note shown on the first page after selfInstall.
func installMessage(r installResult) (kind, text string) {
	switch r {
	case installFresh:
		return "ok", "Clockwork is installed. Next time, open it from the Start menu or the Clockwork shortcut on your desktop. You can delete the file you downloaded."
	case installUpdated:
		return "ok", "Clockwork is updated to " + version + ". You can delete the file you downloaded."
	case installFailed:
		return "error", "Clockwork couldn't install itself, but it's running from the file you downloaded. The log has the details."
	}
	return "", ""
}
