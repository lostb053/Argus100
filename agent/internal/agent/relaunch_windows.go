package agent

// replace starts the new program, since Windows can't swap it into this process.
func replace() error { return relaunch() }
