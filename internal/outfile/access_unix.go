//go:build unix

package outfile

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

type access struct {
	mode   os.FileMode
	user   int
	group  int
	listed bool
}

func readAccess(info os.FileInfo, path string) (access, bool) {
	system, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return access{}, false
	}
	return access{mode: info.Mode().Perm(), user: int(system.Uid), group: int(system.Gid), listed: hasAccessList(path)}, true
}

func (f *File) ownAccess() (access, error) {
	info, err := f.file.Stat()
	if err != nil {
		return access{}, err
	}
	own, ok := readAccess(info, f.temporary)
	if !ok {
		return access{}, errors.ErrUnsupported
	}
	return own, nil
}

func allowedMode(old, own access) os.FileMode {
	user, group, others := old.mode>>6&7, old.mode>>3&7, old.mode&7
	if old.listed {
		return (user & 6) << 6
	}
	if own.group != old.group {
		group &= others
		others = group
	}
	if own.user != old.user {
		group &= user
		others &= user
	}
	return user<<6 | group<<3 | others
}

func (f *File) takeAccess(info os.FileInfo) error {
	old, ok := readAccess(info, f.target)
	if !ok || f.access != nil && *f.access == old {
		return nil
	}
	own, err := f.ownAccess()
	if err != nil {
		return err
	}
	if own.group != old.group {
		f.file.Chown(-1, old.group)
	}
	if own.user != old.user {
		f.file.Chown(old.user, -1)
	}
	if own, err = f.ownAccess(); err != nil {
		return err
	}
	allowed := allowedMode(old, own)
	removeAccessList(f.temporary)
	f.file.Chmod(allowed)
	if own, err = f.ownAccess(); err != nil {
		return err
	}
	if own.listed || own.mode&^allowed != 0 && own != old {
		return fmt.Errorf("cannot give the new file the access rights of the output file %s. More people could read it. %s: %w", f.output, streamAdvice, syscall.EPERM)
	}
	f.access = &old
	return nil
}

func ownerOf(info os.FileInfo) (int, bool) {
	system, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	return int(system.Uid), true
}

func requireTrustedLink(path string, link os.FileInfo) error {
	owner, ok := ownerOf(link)
	if !ok || owner == os.Geteuid() {
		return nil
	}
	folder, err := os.Stat(folderOf(path))
	if err != nil {
		return err
	}
	folderOwner, _ := ownerOf(folder)
	if folder.Mode()&os.ModeSticky == 0 || folder.Mode()&0o002 == 0 || folderOwner == owner {
		return nil
	}
	return fmt.Errorf("the library does not follow the link %s. It belongs to a different user, and each user can make links in its folder: %w", path, syscall.EACCES)
}

func requireReplaceable(found target, output string) error {
	user := os.Geteuid()
	owner, ok := ownerOf(found.old)
	if !ok || user == 0 || user == owner {
		return nil
	}
	folder, err := os.Stat(folderOf(found.path))
	if err != nil {
		return err
	}
	folderOwner, _ := ownerOf(folder)
	if folder.Mode()&os.ModeSticky == 0 || user == folderOwner {
		return nil
	}
	return fmt.Errorf("cannot replace the output file %s. The folder has the sticky bit, and the file belongs to a different user. %s: %w", output, streamAdvice, syscall.EPERM)
}

func isMounted(old, temporary *os.File, folder string) bool {
	oldMount, oldKnown := mountOf(old)
	temporaryMount, temporaryKnown := mountOf(temporary)
	if oldKnown && temporaryKnown {
		return oldMount != temporaryMount
	}
	oldInfo, oldErr := old.Stat()
	folderInfo, folderErr := os.Stat(folder)
	if oldErr != nil || folderErr != nil {
		return false
	}
	oldSystem, oldOK := oldInfo.Sys().(*syscall.Stat_t)
	folderSystem, folderOK := folderInfo.Sys().(*syscall.Stat_t)
	return oldOK && folderOK && oldSystem.Dev != folderSystem.Dev
}

func syncNotSupported(err error) bool {
	return errors.Is(err, errors.ErrUnsupported) || errors.Is(err, syscall.EINVAL)
}

func fileInUse(error) bool {
	return false
}
