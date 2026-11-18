// Web backend for factumn2
package main

// ---------------------------------------------------------------------------
//
// This program can be run primary server
//
// ---------------------------------------------------------------------------

import (
	"os"

	"github.com/alecthomas/kong"

	cmdbase "github.com/abundo/factum2/cmd"
	"github.com/abundo/factum2/internal/buildinfo"
	"github.com/abundo/factum2/web"
)

type startCmd struct {
	web.GuiParams `embed:""`
}

func (c *startCmd) Run() error {
	cmdbase.SetupLog(c.CommonParams)
	return web.GUI(&c.GuiParams)
}

type createAdminCmd struct {
	web.CreateAdminParams `embed:""`
}

func (c *createAdminCmd) Run() error {
	return web.CreateAdmin(&c.CreateAdminParams)
}

type CLI struct {
	Version     kong.VersionFlag      `short:"v" help:"Print version and quit"`
	CreateAdmin createAdminCmd        `cmd:"" name:"createadmin" help:"(Re)create adminstrator"`
	Migrate     cmdbase.MigrateCmd    `cmd:"" help:"Apply schema migrations. Stop factum2-web first if it is running — do not migrate while the GUI holds the database."`
	ShowConfig  cmdbase.ShowConfigCmd `cmd:"" help:"Show configuration"`
	Start       startCmd              `cmd:"" help:"Start factum WEB GUI"`
}

func main() {
	cmdbase.Run(&CLI{}, os.Args[1:], "factum2-web", "Manager factum WEB GUI", buildinfo.Version)
}
