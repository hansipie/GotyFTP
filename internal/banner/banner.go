// Package banner prints the GotyFTP startup banner.
package banner

import (
	"fmt"
	"os"

	"github.com/hansipie/gotyftp/internal/color"
)

// Version is the application version, reported in the banner.
const Version = "0.1.0"

// Print displays the banner with protocol and version information.
func Print(protocol, version string) {
	const (
		line1 = " ▐▛███▜▌   GotyFTP"
		line2 = "▝▜█████▛▘"
		line3 = "  ▘▘ ▝▝"
	)

	cwd, err := os.Getwd()
	if err != nil {
		cwd = "~"
	}

	fmt.Printf("%s %s\n", color.Bold(color.Cyan(line1)), color.Dimmed("v"+version))
	fmt.Printf("%s  %s · Go\n", color.Bold(color.Cyan(line2)), color.Yellow(protocol))
	fmt.Printf("%s    %s\n", color.Bold(color.Cyan(line3)), color.Dimmed(cwd))
	fmt.Println()
}
