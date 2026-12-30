// Package failedruns finds the GitHub Actions run a notification says failed, for the
// dialog that launches an agent to fix it.
//
// GitHub's notification names no run, only a workflow and a branch, so the run is asked for
// when the user opens the dialog and never before: a list of failed runs costs no request.
// The Service remembers the latest runs it found, by their keys, so the launch that follows
// fills its prompt in with what the user was shown, asking GitHub nothing more.
//
// It keeps nothing on disk, knows no other service, and never writes to GitHub.
package failedruns
