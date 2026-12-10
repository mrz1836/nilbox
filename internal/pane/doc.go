// Package pane drives the Pane app, a terminal that hosts coding agents, through its
// command-line tool, runpane, and nothing else.
//
// It finds Pane.app and reads its version (Locate), finds the shim runpane is run
// through (Shim), and runs each command the app uses through an execpath.Runner (Client),
// through env with Pane's variables unset and its tracking off whatever the runner,
// decoding each command's own JSON result
// and mapping its failures to the errors in errors.go. It starts Pane and brings it forward
// through open, and reads and, with Pane quit, turns off a few switches of Pane's own config
// file. It speaks no HTTP and never
// touches Pane's socket: only the CLI's --json output is a stable surface. Every ID it
// reads from Pane, or passes to it, must have the shape of a pane:// link's (ValidID).
package pane
