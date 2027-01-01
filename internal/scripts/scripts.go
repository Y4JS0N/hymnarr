// Package scripts holds the Python scripts. The helper's image has them as
// files, and the plugin writes them beside the programs it carries.
package scripts

import "embed"

//go:embed *.py
var Files embed.FS

// Dir is where they are.
var Dir = "/usr/local/lib"
