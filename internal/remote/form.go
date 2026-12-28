package remote

import (
	"bytes"
	"mime/multipart"
)

func writeForm(buf *bytes.Buffer, f Form) string {
	w := multipart.NewWriter(buf)
	for k, v := range f {
		w.WriteField(k, v) // writing to memory can't fail
	}
	w.Close()
	return w.FormDataContentType()
}
