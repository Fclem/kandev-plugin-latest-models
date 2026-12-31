// Command kandev-plugin-latest-models keeps chosen agent profiles on the newest
// version of their model. Kandev starts it as a gRPC subprocess.
package main

import (
	"context"

	"github.com/kdlbs/kandev/pluginsdk"
)

func main() {
	p := newPlugin()
	go p.engine.Watch(context.Background())
	pluginsdk.Serve(p)
}
