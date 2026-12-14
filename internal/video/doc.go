// Package video owns video presentation for one playback session.
//
// It stays separate from playback control: it receives a player renderer,
// keeps the presentation-specific resources alive, and never owns a second
// player, decoder or stream. The player controller does not import it, and the
// UI dispatches intents instead of touching a surface.
//
// Available reports the path compiled for the target. darwin/arm64 carries the
// tested retained NSOpenGLView bridge. windows/amd64 presents through the
// software bitmap path by default, and linux/amd64 can carry the same path
// behind the mumu_swpresent build tag. Every other target reports
// ModeUnsupported so cross-builds stay honest.
package video
