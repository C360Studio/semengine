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
//	if !watcher.WaitForStartup(ctx) {
//	    return fmt.Errorf("required resource %s unavailable", watcher.Name())
//	}
//
// WaitForStartup returns false when ctx ends, between attempts, and for a nil
// ctx, without calling the check.
package resource
