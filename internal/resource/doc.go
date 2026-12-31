// Package resource waits for a resource another component creates, such as a
// KV bucket or a stream, to become available at startup.
//
// A Watcher calls its check function until it returns nil or the startup
// attempts are used up:
//
//	watcher := resource.NewWatcher(
//	    "ENTITY_STATES",
//	    func(ctx context.Context) error {
//	        _, err := natsClient.GetKeyValueBucket(ctx, "ENTITY_STATES")
//	        return err
//	    },
//	    resource.Config{StartupAttempts: 10, StartupInterval: 500 * time.Millisecond},
//	)
//	if err := watcher.WaitForStartup(ctx); err != nil {
//	    return fmt.Errorf("wait for %s: %w", watcher.Name(), err)
//	}
//
// The Watcher's error says why the last check failed and, when ctx ended the wait, matches ctx's error too.
// WaitForStartup sees ctx end between checks and passes it to the check, and refuses a nil ctx
// without calling the check.
//
// WaitForStream is the wait for a JetStream stream, with pauses that grow.
package resource
