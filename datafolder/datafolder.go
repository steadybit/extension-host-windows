// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Steadybit GmbH

// Package datafolder locks down the folder the service writes its log file to. The installer runs Prepare as SYSTEM
// before it starts the service; the agent's installer does the same for the agent's data folder.
//
// The folder is below ProgramData, where any user may create files and folders, so it may exist already and a user may
// control what is in it. Prepare therefore
//   - keeps nothing a user may own or may have written: it is moved aside with a rename, which neither follows links
//     nor descends into the entry;
//   - decides what to trust on a handle that was opened without following a link. Checking a path and then using the
//     path again would let the entry be swapped in between;
//   - writes permissions with SetKernelObjectSecurity, which changes that one object and does not propagate into the
//     tree below it.
package datafolder

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Path is named after the installer's Manufacturer and ProductName, next to the agent's "Steadybit Agent".
var Path = filepath.Join(os.Getenv("ProgramData"), "Steadybit GmbH", "Steadybit Windows Host Extension")

// LogFileName must not be left in the folder if it is untrusted: the service appends to it as SYSTEM.
const LogFileName = "extension-host-windows.log"

const (
	// Full control for SYSTEM and Administrators only, and nothing inherited from ProgramData: the log may hold
	// data that other users must not read.
	folderSDDL = "D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)"
	fileSDDL   = "D:P(A;;FA;;;SY)(A;;FA;;;BA)"

	readOnlyAccess = windows.FILE_GENERIC_READ | windows.FILE_GENERIC_EXECUTE

	accessAllowedCallbackAceType = 9
)

// Prepare makes dataFolder a folder only SYSTEM and administrators can change. What it moves or skips is written to
// out, which ends up in the installer's log.
func Prepare(dataFolder string, out io.Writer) error {
	p := preparation{out: out, stamp: time.Now().UTC().Format("20060102150405")}

	if err := p.requireTrustedVendorFolder(filepath.Dir(dataFolder)); err != nil {
		return err
	}

	existing, err := open(dataFolder, windows.READ_CONTROL|windows.WRITE_DAC)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return createFolder(dataFolder, folderSDDL)
	case err != nil && !errors.Is(err, windows.ERROR_ACCESS_DENIED):
		return err
	case err != nil || !existing.hasTrustedOwner() || !(existing.isLink() || existing.isDirectory()):
		existing.close()
		aside := fmt.Sprintf("%s.untrusted-%s", dataFolder, p.stamp)
		_, _ = fmt.Fprintf(out, "%s is not owned by SYSTEM or an administrator. Moving it to %s\n", dataFolder, aside)
		if err := os.Rename(dataFolder, aside); err != nil {
			return fmt.Errorf("%s is not owned by SYSTEM or an administrator and could not be moved away (%w). Remove it and run the installation again", dataFolder, err)
		}
		return createFolder(dataFolder, folderSDDL)
	}
	defer existing.close()

	if existing.isLink() {
		return fmt.Errorf("%s is a link. The installer cannot restrict access to a linked folder. Replace the link with a folder and run the installation again", dataFolder)
	}
	// A folder that is protected already keeps its access control list, with what an administrator added to it.
	if !existing.isDACLProtected() {
		if err := existing.setDACL(folderSDDL); err != nil {
			return fmt.Errorf("cannot restrict access to %s: %w", dataFolder, err)
		}
	}
	// From here on no user can add an entry to the folder.
	return p.sweep(dataFolder, existing.finalPath)
}

type preparation struct {
	out   io.Writer
	stamp string
}

// Whoever controls the parent can rename the data folder away and put another in its place. ProgramData lets any user
// create a folder there and own it; a folder SYSTEM created cannot be renamed or replaced by a user, which is why the
// data folder may be addressed by path afterwards. The folder is shared with the agent and is not changed.
func (p *preparation) requireTrustedVendorFolder(vendorFolder string) error {
	folder, err := open(vendorFolder, windows.READ_CONTROL)
	if errors.Is(err, os.ErrNotExist) {
		return os.Mkdir(vendorFolder, 0755)
	}
	if err == nil {
		defer folder.close()
	}
	if err != nil || folder.isLink() || !folder.isDirectory() || !folder.hasTrustedOwner() {
		return fmt.Errorf("%s is a link or is not owned by SYSTEM or an administrator. Remove or rename it and run the installation again", vendorFolder)
	}
	return nil
}

// sweep moves everything out of the way that a user may have put into the folder before it was locked down.
func (p *preparation) sweep(dataFolder string, dataFolderPath string) error {
	entries, err := os.ReadDir(dataFolder)
	if err != nil {
		return err
	}
	quarantine := filepath.Join(dataFolder, "pre-lockdown-"+p.stamp)
	quarantineCreated := false
	for _, dirEntry := range entries {
		name := dirEntry.Name()
		path := filepath.Join(dataFolder, name)
		if keep(path, dataFolderPath+`\`+name) {
			continue
		}
		if !quarantineCreated {
			if err := createFolder(quarantine, folderSDDL); err != nil {
				return err
			}
			quarantineCreated = true
		}
		err := os.Rename(path, filepath.Join(quarantine, name))
		switch {
		case err == nil:
			_, _ = fmt.Fprintf(p.out, "Moved %s to %s\n", path, quarantine)
		case errors.Is(err, os.ErrNotExist):
		case strings.EqualFold(name, LogFileName):
			return fmt.Errorf("%s could not be moved to %s (%w). Close the programs using it and run the installation again", path, quarantine, err)
		default:
			// The service neither reads it nor writes to it.
			_, _ = fmt.Fprintf(p.out, "Leaving %s in place, it could not be moved to %s: %v\n", path, quarantine, err)
		}
	}
	return nil
}

// keep reports whether the entry is the file or folder at exactly this location (no link on the way to it, no second
// name through a hard link) that only SYSTEM and administrators could have changed. The owner alone does not say that:
// what SYSTEM creates inside a folder a user had prepared inherits that user's write access. A folder must also carry
// a protected access control list, as only those created here do; any other may hold what users added earlier.
func keep(path string, expectedFinalPath string) bool {
	e, err := open(path, windows.READ_CONTROL|windows.WRITE_DAC)
	if err != nil {
		return false
	}
	defer e.close()

	if e.isLink() || !strings.EqualFold(e.finalPath, expectedFinalPath) || !e.hasTrustedOwner() {
		return false
	}
	if e.isDirectory() {
		if !e.isDACLProtected() {
			return false
		}
		return e.writableByTrustedOnly()
	}
	if e.info.NumberOfLinks != 1 || !e.writableByTrustedOnly() {
		return false
	}
	// It inherited read access for users from the folder as it was before.
	return e.setDACL(fileSDDL) == nil
}

// entry is a file or folder opened without following a link, with what was read from that handle.
type entry struct {
	handle    windows.Handle
	info      windows.ByHandleFileInformation
	finalPath string
	sd        *windows.SECURITY_DESCRIPTOR
}

func open(path string, access uint32) (*entry, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	// FILE_FLAG_BACKUP_SEMANTICS is needed to open a folder.
	handle, err := windows.CreateFile(name, access|windows.FILE_READ_ATTRIBUTES,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	e := &entry{handle: handle}
	if err := e.read(); err != nil {
		e.close()
		return nil, &os.PathError{Op: "inspect", Path: path, Err: err}
	}
	return e, nil
}

func (e *entry) read() error {
	if err := windows.GetFileInformationByHandle(e.handle, &e.info); err != nil {
		return err
	}
	buffer := make([]uint16, windows.MAX_LONG_PATH)
	length, err := windows.GetFinalPathNameByHandle(e.handle, &buffer[0], uint32(len(buffer)), 0)
	if err != nil {
		return err
	}
	if length > uint32(len(buffer)) {
		return windows.ERROR_FILENAME_EXCED_RANGE
	}
	e.finalPath = windows.UTF16ToString(buffer[:length])

	e.sd, err = windows.GetSecurityInfo(e.handle, windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	return err
}

func (e *entry) close() {
	if e != nil {
		_ = windows.CloseHandle(e.handle)
	}
}

func (e *entry) isLink() bool {
	return e.info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0
}

func (e *entry) isDirectory() bool {
	return e.info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0
}

func (e *entry) hasTrustedOwner() bool {
	owner, _, err := e.sd.Owner()
	return err == nil && owner != nil && isTrusted(owner)
}

func (e *entry) isDACLProtected() bool {
	control, _, err := e.sd.Control()
	return err == nil && control&windows.SE_DACL_PROTECTED != 0
}

func (e *entry) writableByTrustedOnly() bool {
	dacl, _, err := e.sd.DACL()
	// No access control list lets everyone change the entry.
	if err != nil || dacl == nil {
		return false
	}
	for i := uint32(0); i < uint32(dacl.AceCount); i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(dacl, i, &ace); err != nil {
			return false
		}
		switch ace.Header.AceType {
		case windows.ACCESS_DENIED_ACE_TYPE:
		// A callback (conditional) entry has the same layout, and its condition may hold.
		case windows.ACCESS_ALLOWED_ACE_TYPE, accessAllowedCallbackAceType:
			sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
			if ace.Mask&^readOnlyAccess != 0 && !isTrusted(sid) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func (e *entry) setDACL(sddl string) error {
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return err
	}
	return windows.SetKernelObjectSecurity(e.handle,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, sd)
}

// createFolder creates the folder together with its access control list, so that there is no moment at which it has
// the one inherited from its parent.
func createFolder(path string, sddl string) error {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return err
	}
	sa := windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}
	if err := windows.CreateDirectory(name, &sa); err != nil {
		return &os.PathError{Op: "mkdir", Path: path, Err: err}
	}
	return nil
}

func isTrusted(sid *windows.SID) bool {
	return sid.IsWellKnown(windows.WinLocalSystemSid) || sid.IsWellKnown(windows.WinBuiltinAdministratorsSid) ||
		isAdministrator(sid)
}

var procNetLocalGroupGetMembers = windows.NewLazySystemDLL("netapi32.dll").NewProc("NetLocalGroupGetMembers")

const maxPreferredLength = 0xFFFFFFFF

// What an elevated administrator creates belongs to the administrator's own account, not to the Administrators group
// (the default since Windows Vista). Only direct members of the group are trusted: they come from the local account
// database, while membership through a domain group, such as Domain Admins, needs a domain controller.
func isAdministrator(sid *windows.SID) bool {
	administrators, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if err != nil {
		return false
	}
	// The group name without "BUILTIN\", which is localized.
	group, _, _, err := administrators.LookupAccount("")
	if err != nil {
		return false
	}
	name, err := windows.UTF16PtrFromString(group)
	if err != nil {
		return false
	}
	var buffer *byte
	var read, total uint32
	status, _, _ := procNetLocalGroupGetMembers.Call(0, uintptr(unsafe.Pointer(name)), 0,
		uintptr(unsafe.Pointer(&buffer)), maxPreferredLength, uintptr(unsafe.Pointer(&read)),
		uintptr(unsafe.Pointer(&total)), 0)
	if status != 0 {
		return false
	}
	defer func() { _ = windows.NetApiBufferFree(buffer) }()

	// LOCALGROUP_MEMBERS_INFO_0 holds just the member's SID.
	for _, member := range unsafe.Slice((**windows.SID)(unsafe.Pointer(buffer)), read) {
		if windows.EqualSid(member, sid) {
			return true
		}
	}
	return false
}
