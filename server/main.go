// Command kandev-plugin-latest-models keeps chosen agent profiles on the newest
// version of their model. Kandev starts it as a gRPC subprocess.
package main

import "github.com/kdlbs/kandev/pluginsdk"

func main() {
	pluginsdk.Serve(newPlugin())
}
