//go:build !windows

package pdfengine

func openPDFium(path, hint string) (Document, error) {
	return nil, errPDFiumUnavailable
}
