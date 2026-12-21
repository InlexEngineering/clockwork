package main

import "mime"

func init() {
	// So the web app manifest is served with its proper type.
	_ = mime.AddExtensionType(".webmanifest", "application/manifest+json")
}
