package fs

type FsError struct {
	Message string
}

func (this *FsError) Error() string {
	if this.Message == "" {
		return "fs error"
	}
	return this.Message
}

type NotFoundError struct{ FsError }
type NotReadableError struct{ FsError }
type NotWritableError struct{ FsError }
type ReadError struct{ FsError }
type WriteError struct{ FsError }
type OpenError struct{ FsError }
type AlreadyExistsError struct{ FsError }
type HashError struct{ FsError }
type OperationError struct{ FsError }
type PermissionError struct{ FsError }
type TypeError struct{ FsError }
type SymlinkError struct{ FsError }
type StatError struct{ FsError }
