// SPDX-License-Identifier: Apache-2.0

package model

import "fmt"

// Found collects what an extractor finds in one repository: at most
// MaxComponents components and as many warnings. What comes after that is
// dropped, and one more warning says so. The extractor then stops reading.
type Found struct {
	Components []Component
	Warnings   []Warning

	files  string
	isFull bool
}

// NewFound takes the plural name of the files that the extractor reads.
func NewFound(files string) *Found { return &Found{files: files} }

// IsFull reports whether something was dropped.
func (f *Found) IsFull() bool { return f.isFull }

// Add reports whether there was room for the component.
func (f *Found) Add(c Component) bool {
	if len(f.Components) >= MaxComponents {
		f.Fill(c.File)
		return false
	}
	f.Components = append(f.Components, c)
	return true
}

// Warn adds a warning or a note.
func (f *Found) Warn(w Warning) {
	if len(f.Warnings) >= MaxComponents {
		f.Fill(w.File)
		return
	}
	f.Warnings = append(f.Warnings, w)
}

// Fill records that the reading ended in file.
func (f *Found) Fill(file string) {
	if f.isFull {
		return
	}
	f.isFull = true
	f.Warnings = append(f.Warnings, Warning{
		Code: WarnTooLarge, File: file,
		Message: fmt.Sprintf("more than %d components or notes; the rest of the %s of the repository is not read", MaxComponents, f.files),
	})
}
