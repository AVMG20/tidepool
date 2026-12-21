package functions

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	laravel "go.laravel.com"

	"app/models"
	"app/objects"
	"app/tursodb"
)

// StoragePrefix namespaces a bucket in a hook's table: "storage.avatars"
// hooks the avatars bucket and "storage.*" every bucket.
const StoragePrefix = "storage."

// StorageEvents are the events a hook on a bucket may attach to.
// before_upload runs once a file is received and before it is stored (check
// w.New's bucket, name, size and content_type, or Reject it); on_upload and
// on_delete run after the fact, asynchronously.
var StorageEvents = []string{"before_upload", "on_upload", "on_delete"}

// maxQueuedStorageEvents bounds the storage events waiting for the next run
// of the async hooks; past it, events are dropped like a slow subscriber's.
const maxQueuedStorageEvents = 10000

type storageEvent struct {
	ref   string
	event string
	obj   objects.Object
	actor tursodb.Actor
}

// BeforeUpload runs the enabled before_upload hooks of the object's bucket.
// A hook's error refuses the upload.
func (rt *Runtime) BeforeUpload(ctx context.Context, ref string, obj objects.Object, actor tursodb.Actor) error {
	state, err := rt.state(ctx, ref)
	if err != nil || state == nil {
		return err
	}

	const event = "before_upload"
	table := StoragePrefix + obj.Bucket
	for _, fn := range state.hooked(table, event) {
		write := sdkWrite("before", "upload", table, fileRecord(obj), nil, actor)
		res := rt.invoke(ctx, invocation{state: state, fn: fn, trigger: event, entry: entryHook, timeout: HookTimeout, user: write.User, write: write})
		rt.record(ctx, fn, event, res, statusOf(res.Err, http.StatusOK))
		if res.Err != nil {
			return rejection(fn, event, res.Err)
		}
	}
	return nil
}

// StorageChanged queues the on_upload or on_delete hooks of an object's
// bucket for the next run of the async hooks.
func (rt *Runtime) StorageChanged(ref, event string, obj objects.Object, actor tursodb.Actor) {
	rt.storageMu.Lock()
	defer rt.storageMu.Unlock()
	if len(rt.storageEvents) < maxQueuedStorageEvents {
		rt.storageEvents = append(rt.storageEvents, storageEvent{ref: ref, event: event, obj: obj, actor: actor})
	}
}

// storageInvocations takes the queued storage events and returns the hook
// runs they trigger.
func (rt *Runtime) storageInvocations(ctx context.Context) []invocation {
	rt.storageMu.Lock()
	events := rt.storageEvents
	rt.storageEvents = nil
	rt.storageMu.Unlock()

	var out []invocation
	for _, e := range events {
		state, err := rt.state(ctx, e.ref)
		if err != nil {
			laravel.Report(ctx, err)
		}
		if state == nil {
			continue
		}
		table := StoragePrefix + e.obj.Bucket
		_, op, _ := strings.Cut(e.event, "_")
		for _, fn := range state.hooked(table, e.event) {
			var newRow, oldRow map[string]any
			if op == "delete" {
				oldRow = fileRecord(e.obj)
			} else {
				newRow = fileRecord(e.obj)
			}
			write := sdkWrite("on", op, table, newRow, oldRow, e.actor)
			out = append(out, invocation{state: state, fn: fn, trigger: e.event, entry: entryHook, timeout: HookTimeout, user: write.User, write: write})
		}
	}
	return out
}

func fileRecord(obj objects.Object) map[string]any {
	return map[string]any{"bucket": obj.Bucket, "name": obj.Name, "size": obj.Size, "content_type": obj.ContentType}
}

// hookMatches reports whether a hook's table covers table: "*" covers every
// database table and "storage.*" every bucket.
func hookMatches(hook, table string) bool {
	if strings.HasPrefix(table, StoragePrefix) {
		return hook == table || hook == StoragePrefix+"*"
	}
	return hook == "*" || hook == table
}

func checkHook(h models.FunctionHook) error {
	if bucket, ok := strings.CutPrefix(h.Table, StoragePrefix); ok {
		if !slices.Contains(StorageEvents, h.Event) {
			return fmt.Errorf("%w: a storage hook's event %q must be one of %v", tursodb.ErrInvalid, h.Event, StorageEvents)
		}
		if bucket != "*" && !objects.ValidBucketName(bucket) {
			return fmt.Errorf("%w: hook table %q must be \"storage.\" and a bucket name, or \"storage.*\"", tursodb.ErrInvalid, h.Table)
		}
		return nil
	}
	if !slices.Contains(Events, h.Event) {
		return fmt.Errorf("%w: hook event %q must be one of %v (or %v on a \"storage.<bucket>\" table)", tursodb.ErrInvalid, h.Event, Events, StorageEvents)
	}
	if h.Table != "*" && !tursodb.ValidIdent(h.Table) {
		return fmt.Errorf("%w: hook table %q must be a table name, \"*\", or \"storage.<bucket>\"", tursodb.ErrInvalid, h.Table)
	}
	return nil
}
