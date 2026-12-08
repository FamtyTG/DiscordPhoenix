package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"github.com/FamtyTG/DiscordPhoenix/internal/gui"
	"github.com/FamtyTG/DiscordPhoenix/internal/patcher"
)

func main() {
	cliMode := flag.Bool("cli", false, "Run installer in CLI mode without GUI")
	installDir := flag.String("output", patcher.DefaultInstallDir(), "Target installation directory")
	noExperiments := flag.Bool("no-experiments", false, "Do not patch Experiments settings")
	removeOld := flag.Bool("remove-old", false, "Uninstall existing standard Discord")
	shortcuts := flag.Bool("shortcuts", false, "Create Desktop and Start Menu shortcuts")
	startup := flag.Bool("startup", false, "Add Discord Phoenix to Windows startup")
	launch := flag.Bool("launch", false, "Launch Discord Phoenix after installation")
	flag.Parse()

	if !*cliMode {
		if err := gui.Run(); err != nil {
			fmt.Fprintf(os.Stderr, "GUI error: %v\n", err)
			os.Exit(1)
		}
		return
	}

	opts := patcher.InstallOptions{
		InstallDir:        *installDir,
		EnableExperiments: !*noExperiments,
		RemoveOldDiscord:  *removeOld,
		CreateShortcuts:   *shortcuts,
		AddToStartup:      *startup,
		LaunchAfter:       *launch,
		OnStatus: func(s string) {
			fmt.Printf("[STATUS] %s\n", s)
		},
		OnLog: func(line string) {
			fmt.Println(line)
		},
	}

	res, err := patcher.Install(context.Background(), opts)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Install failed: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("Installed Discord Phoenix %s to %s (%s)\n", res.Version, res.InstallDir, res.ExecutablePath)
}
