package cloudsync

import (
	"path"
	"strings"
)

// ActivityFileName is the coding agents' activity log's file, beside the
// sync file: in the same gist, the same WebDAV folder, or next to the S3
// object. It is a file of its own so that the sync file, and every copy
// of the app that reads it, stay as they are.
const ActivityFileName = "finallyshell-activity.json"

// Beside is a remote for the file name next to r's file, on the same
// service with the same credentials; nil for a remote it does not know.
// For S3, the object is in the folder of r's key: "sync/x.json" gives
// "sync/<name>".
func Beside(r Remote, name string) Remote {
	switch x := r.(type) {
	case *Gist:
		c := *x
		c.File = name
		return &c
	case *WebDAV:
		c := *x
		c.File = name
		return &c
	case *S3:
		c := *x
		key := strings.TrimLeft(x.Key, "/")
		if key == "" {
			key = FileName
		}
		if dir := path.Dir(key); dir != "." {
			c.Key = dir + "/" + name
		} else {
			c.Key = name
		}
		return &c
	}
	return nil
}
