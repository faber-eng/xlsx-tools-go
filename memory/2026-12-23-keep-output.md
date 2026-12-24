# A failed export keeps the old output file

Date: 2026-12-23. The owner approved it for all outputs.

`internal/outfile` writes to a temporary file in the folder of the output and renames it at the end. It has the same rules as `src/file-output.ts` of the npm package.

- **Rename, not copy.** A copy at the end keeps access lists, but a full disk or a kill during the copy destroys the old file.
- **Access lists.** The new file does not keep them. The owner accepted this with a clear warning in the README. The way out is `os.Create` and `NewWriter`.
- **Linux access lists.** With a list, the group bits of the mode show the mask, not the rights of the group. So an old file with a list gives a new file with 0600. This is a difference from npm, because Node.js cannot see the list.
- **Inherited lists.** The code removes the list that the temporary file gets from its folder only when an old file exists. A new file keeps it, as with `os.Create`.
- **The mode never grows.** When the group or the owner cannot stay, a class of users can move to another class, so the bits get smaller. The code reads the result from the open file and does not use the errors of the calls, because some mounts refuse them.
- **One mounted file.** The rename gives `EBUSY`, and the device number does not always show the mount. The code compares `mnt_id` in `/proc/self/fdinfo` for the old and the temporary file.
- **One commit point.** `TemplateWriter.commitOutput` changes the state under `stopMu` directly before the rename. An `Abort` before it wins. An `Abort` after it changes nothing. `Abort` does not wait, so the output can change until `Close` returns.
- **A failed write.** `outfile.File` keeps the first write error, and `Commit` returns it. `LazyFile` is public, and `defer file.Close()` after a full disk must not put a half file at the path.
- **The advice for a direct write is `os.Create`.** `os.OpenFile` without `os.O_TRUNC` keeps the end of a longer old file, and the zip is broken.
- **No `ReplaceFileW` on Windows.** It keeps the access list, but it has failure states where the old file has a different name.
- **Folders.** `filepath.Join` and `filepath.Dir` remove `..` from the text, but the system follows a folder link first. The code uses `filepath.Split` and puts the name behind the folder.
- **Links in `/tmp`.** The code walks links by itself, so it needs the rule of `fs.protected_symlinks`.
- `/proc/<pid>/fd/<n>`, `/dev/fd/<n>` and `/dev/stdout` name a file that is open already, so they get the bytes directly.
- **CI.** macOS runs only Go 1.27, because GitHub runs 5 macOS jobs at the same time at most.
- **The disk wait (fsync), 2026-12-24.** `internal/outfile` waits only when an old file exists directly before the rename. The wait on each file made an export of many small files 2 to 5 times slower in v0.20.0. Instruction counts do not show this cost: measure the time and the processor time in pairs. Do not remove the wait for an old file: a power failure after the rename can leave an empty file.
