package main

// The ChimeraGPU test ground (Dec 9 2026): tools for running one model split by layers across computers.
// A split model's stages talk to each other directly (InferSSD's inferssd-stage tool on the chimera-stage
// branch: each stage runs a block of layers with its own SSD expert streaming and passes the residual on),
// never through the hub. What lives here is what Chimera needs to try that on a home network:
//
//	chimera pool link     a TCP link emulator: a recorded Wi-Fi trace's delays (or a fixed link) between two
//	                      local stages, so a split can be measured as if its stages were on two computers
//	chimera pool profiles builds the link profiles the emulator reads from the link logger's ping traces
//	chimera pool plan     predicts each layer cut's speed from a run's per-layer events and a link profile
//
// None of it runs inside the app yet; see ~/Desktop/ChimeraGPU/REPORT.md for what was measured with it.

import (
	"fmt"
	"os"
)

const poolUsage = `chimera pool: tools for splitting one model across computers (ChimeraGPU test ground)

  chimera pool link --listen ADDR --to ADDR --profile NAME [--profiles FILE] [--log FILE]
      relay TCP between two local stages through an emulated link (a recorded Wi-Fi trace or a fixed one)
  chimera pool profiles --links DIR [--out FILE] [--mbps N,N,...]
      build link profiles from the link logger's ping traces (ping-<computer>.csv) plus fixed ones
  chimera pool plan --run HEAD.json [--profile NAMES|all] [--profiles FILE] [--fp16]
      predict a split's speed over each link from a run that measured its head and tail on this computer
  chimera pool serve --model FIRST.gguf --layers FIRST:LAST [--files DIR] [--listen :7496]
      share, on the home network behind a random token, only what one stage of the model reads
  chimera pool fetch --from http://HOST:PORT/TOKEN [--out DIR]
      on the other computer: bring that stage's ranges into sparse copies of the shards, checked
`

// runPoolCLI is `chimera pool ...`: the ChimeraGPU tools. Returns the exit code.
func runPoolCLI(args []string) int {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, poolUsage)
		return 2
	}
	switch args[0] {
	case "link":
		return runPoolLinkCLI(args[1:])
	case "profiles":
		return runPoolProfilesCLI(args[1:])
	case "plan":
		return runPoolPlanCLI(args[1:])
	case "serve":
		return runPoolServeCLI(args[1:])
	case "fetch":
		return runPoolFetchCLI(args[1:])
	case "-h", "--help", "help":
		fmt.Print(poolUsage)
		return 0
	}
	fmt.Fprintf(os.Stderr, "chimera pool: unknown tool %q\n\n%s", args[0], poolUsage)
	return 2
}
