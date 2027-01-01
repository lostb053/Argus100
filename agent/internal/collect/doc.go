// Package collect talks to machines: the one the agent runs on, called Local, and
// remote Linux hosts over SSH. Another agent can be read too. All of them fill the
// same Snapshot.
//
// What it measures:
//   - types.go has the Snapshot. local.go, ssh.go and agent.go fill it, with the
//     help of linuxparse.go, swap_*.go and usage_windows.go.
//   - units*.go lists containers and system services.
//   - smart*.go reads the health of drives, and elevated_windows.go what only an
//     administrator may read of it.
//   - folder.go looks for the newest file of a backup.
//   - failure.go sorts out why a machine didn't answer.
//
// What it does:
//   - ways*.go finds out how something runs, and starts it.
//   - control*.go lists what runs, stops and restarts it, and reads its log
//     together with logfile.go.
//   - script*.go runs the scripts that people wrote.
//   - keys.go lets phones in over SSH, and admin_*.go does what Windows has to
//     ask an administrator for.
package collect
