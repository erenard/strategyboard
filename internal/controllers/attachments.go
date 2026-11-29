// forum.Attachments: app/controllers/forum/Attachments.java.
package controllers

import (
	"errors"
	"os"
	"path/filepath"

	"strategyboard/internal/web"
)

// AttachmentsDownload is forum.Attachments.download(Long id), @Check(Profile.REPLYER).
//
// Two deliberate deviations from the Java body, both recorded in the migration plan:
//   - Play opens a FileInputStream and lets FileNotFoundException become a 500 (golden
//     attachments-logged answers 500 for the row whose file was deleted). A missing file is a 404 here.
//   - Play writes the whole 64 KiB buffer on every read, so the response is padded with NUL bytes to
//     the next multiple of 64 KiB. The bytes are sent as they are on disk instead.
func AttachmentsDownload(ctx *web.Ctx) error {
	id, err := web.ParseID(ctx.RouteArg("id"))
	if err != nil {
		return err
	}
	attachment, err := ctx.Store.AttachmentByID(id)
	if err = err404(err, "controllers: no attachment "+ctx.RouteArg("id")); err != nil {
		return err
	}

	path := filepath.Join(ctx.App.Config.AttachmentsPath, attachment.RealFilename)
	body, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return web.NotFound("controllers: no attachment file " + path)
		}
		return err
	}
	return web.File(body, attachment.Mimetype, attachment.Filename)
}
