package main

import (
	"fmt"
	"os"

	"github.com/mibatman1/crossharing/core/internal/core"
)

func main() {
	eng := core.NewEngine()
	if err := eng.Init(`{"device_name":"crosharing-cli"}`); err != nil {
		fmt.Fprintf(os.Stderr, "init error: %v\n", err)
		os.Exit(1)
	}
	defer eng.Shutdown()

	method := "version"
	if len(os.Args) > 1 {
		method = os.Args[1]
	}

	resp := eng.Call(fmt.Sprintf(`{"method":%q}`, method))
	fmt.Println(resp)
}
