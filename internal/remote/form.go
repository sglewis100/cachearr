package remote

import (
	"bytes"
	"cmp"
	"mime/multipart"
)

func writeForm(buf *bytes.Buffer, f Form) string { return writeUpload(buf, Upload{Form: f}) }

func writeUpload(buf *bytes.Buffer, u Upload) string {
	w := multipart.NewWriter(buf)
	for k, v := range u.Form {
		w.WriteField(k, v) // writing to memory can't fail
	}
	if u.Name != "" {
		f, _ := w.CreateFormFile(cmp.Or(u.Field, "file"), u.Name)
		f.Write(u.File)
	}
	w.Close()
	return w.FormDataContentType()
}
