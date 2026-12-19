// Terraform provider for the Hevy workout app.
package main

import (
	"context"
	"flag"
	"log"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"

	"github.com/Graham-M/terraform-provider-hevy/internal/provider"
)

// Generate the docs (tfplugindocs reads the provider schema and examples/).
//
//go:generate go run github.com/hashicorp/terraform-plugin-docs/cmd/tfplugindocs@v0.25.0 generate --provider-name hevy

// version is set by goreleaser at release time:
//
//	-ldflags "-X main.version={{.Version}}"
var version = "dev"

func main() {
	var debug bool
	flag.BoolVar(&debug, "debug", false, "set to true to run the provider with support for debuggers like delve")
	flag.Parse()

	err := providerserver.Serve(context.Background(), provider.New(version), providerserver.ServeOpts{
		Address: "registry.terraform.io/graham-m/hevy",
		Debug:   debug,
	})
	if err != nil {
		log.Fatal(err.Error())
	}
}
