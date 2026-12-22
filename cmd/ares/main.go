package main

import (
	"os"

	_ "ares/integrations" // гарантирует компиляцию и init() всех файлов интеграций
	"ares/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:]))
}
