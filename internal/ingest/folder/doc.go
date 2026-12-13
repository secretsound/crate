// Package folder watches local directories and imports new files into Crate.
//
// Mount a host folder into the container, then add the path as it appears
// inside the container. For example:
//
//	podman run -v /mnt/nas/scans:/mnt/scans:Z
//
// Docker accepts the same -v flag. Then add /mnt/scans as a source. The path
// has to be absolute. Do not point a source at Crate's own originals,
// archive, thumbnails or backups directories. /data/consume and /data/scans
// are fine.
//
// The built-in source named "Consume folder" is CRATE_CONSUME_DIR. Its path
// comes from configuration and stays read-only; it can be turned off. Extra
// folders default to moving a file into a "processed" subdirectory after a
// successful import, so a mounted folder is not emptied. The consume folder
// still deletes a file after import, which is what it did before, unless that
// setting is changed.
//
// Each folder has its own poller. Polling (rather than inotify) is the same
// mechanism as the original consume folder and works on SMB and NFS mounts,
// which is where scanners usually drop files.
package folder
