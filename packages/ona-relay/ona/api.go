package ona

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// ServeAPI serves the inbox's JSON API under /api/inbox, the one the web
// inbox (inbox.html) uses. Every call, reads included, needs the X-Ona
// header, which another site's page can't send.
func (in *Inbox) ServeAPI(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Ona") != "1" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "Missing X-Ona header."})
		return
	}
	// Files: the upload is the file itself, not JSON
	if r.Method == http.MethodPost && r.URL.Path == "/api/inbox/files" {
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxFileSize))
		if err != nil {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": fmt.Sprintf("The file is larger than %d MB.", maxFileSize>>20)})
			return
		}
		name, _ := url.PathUnescape(r.Header.Get("X-File-Name"))
		att, err := in.Upload(name, r.Header.Get("Content-Type"), data)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, att)
		return
	}
	if r.Method == http.MethodPost && r.URL.Path == "/api/inbox/picture" {
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxPicture))
		if err != nil {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": fmt.Sprintf("The picture is larger than %d KB.", maxPicture>>10)})
			return
		}
		up, err := in.UploadPicture(data)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, up)
		return
	}
	if id, ok := strings.CutPrefix(r.URL.Path, "/api/inbox/emoji/"); ok && r.Method == http.MethodGet {
		data, typ, ok := in.Picture(id)
		if !ok {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "That picture isn't here."})
			return
		}
		h := w.Header()
		h.Set("Content-Type", typ)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Content-Security-Policy", "sandbox")
		h.Set("Cache-Control", "private, no-store")
		w.Write(data)
		return
	}
	if id, ok := strings.CutPrefix(r.URL.Path, "/api/inbox/files/"); ok && r.Method == http.MethodGet {
		att, data, err := in.OpenFile(r.Context(), id)
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
			return
		}
		// The page makes its own link from this; never shown as a page here
		h := w.Header()
		h.Set("Content-Type", "application/octet-stream")
		h.Set("X-File-Type", att.Type)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Content-Security-Policy", "sandbox")
		h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": att.Name}))
		h.Set("Cache-Control", "private, no-store")
		w.Write(data)
		return
	}
	var body struct {
		Link      string `json:"link"`
		Address   string `json:"address"`
		PubKey    string `json:"pubkey"`
		Signature string `json:"signature"`
		Alias     string `json:"alias"`
		SendRequest
		MarkRequest
		SendersRequest
		ReactRequest
		FolderRequest
	}
	if r.Method != http.MethodGet {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256*1024)).Decode(&body); err != nil && err.Error() != "EOF" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Couldn't read the request."})
			return
		}
	}
	fail := func(err error) { writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()}) }
	switch route := r.Method + " " + r.URL.Path; route {
	case "GET /api/inbox":
		in.Tick()
		writeJSON(w, http.StatusOK, in.Status())
	case "POST /api/inbox/refresh":
		in.StartRefresh(true)
		writeJSON(w, http.StatusOK, in.Status())
	case "POST /api/inbox/connect":
		if err := in.Connect(body.Link); err != nil {
			fail(err)
			return
		}
		writeJSON(w, http.StatusOK, in.Status())
	case "POST /api/inbox/disconnect":
		if err := in.Disconnect(); err != nil {
			fail(err)
			return
		}
		writeJSON(w, http.StatusOK, in.Status())
	case "GET /api/inbox/address":
		writeJSON(w, http.StatusOK, in.Name())
	case "PUT /api/inbox/address":
		if _, err := in.SetAddress(r.Context(), body.Address); err != nil {
			fail(err)
			return
		}
		in.StartRefresh(true)
		if r.URL.Query().Has("brief") {
			writeJSON(w, http.StatusOK, in.Name())
			return
		}
		writeJSON(w, http.StatusOK, in.Status())
	case "PUT /api/inbox/signature":
		if err := in.SetSignature(body.Signature); err != nil {
			fail(err)
			return
		}
		writeJSON(w, http.StatusOK, in.Status())
	case "POST /api/inbox/contacts":
		if _, err := in.NameContact(r.Context(), body.PubKey, body.Address); err != nil {
			fail(err)
			return
		}
		writeJSON(w, http.StatusOK, in.Status())
	case "PUT /api/inbox/alias":
		if err := in.SetAlias(body.PubKey, body.Alias); err != nil {
			fail(err)
			return
		}
		writeJSON(w, http.StatusOK, in.Status())
	case "POST /api/inbox/marks":
		if err := in.Mark(body.MarkRequest); err != nil {
			fail(err)
			return
		}
		writeJSON(w, http.StatusOK, in.Status())
	case "POST /api/inbox/folders":
		id, err := in.Folder(body.FolderRequest)
		if err != nil {
			fail(err)
			return
		}
		writeJSON(w, http.StatusOK, struct {
			InboxStatus
			Folder string `json:"folder"`
		}{in.Status(), id})
	case "POST /api/inbox/accept", "POST /api/inbox/block":
		var err error
		if on := body.Accept; route == "POST /api/inbox/accept" && on != nil {
			err = in.Accept(body.Keys, *on)
		} else if on := body.Block; route == "POST /api/inbox/block" && on != nil {
			err = in.Block(body.Keys, *on)
		} else {
			err = errors.New("say accept or block: true or false")
		}
		if err != nil {
			fail(err)
			return
		}
		writeJSON(w, http.StatusOK, in.Status())
	case "POST /api/inbox/forget":
		if body.Forget == nil {
			fail(errors.New("say forget: true or false"))
			return
		}
		if err := in.Forget(body.Keys, body.IDs, *body.Forget); err != nil {
			fail(err)
			return
		}
		writeJSON(w, http.StatusOK, in.Status())
	case "POST /api/inbox/recheck":
		if err := in.Recheck(body.Keys); err != nil {
			fail(err)
			return
		}
		writeJSON(w, http.StatusOK, in.Status())
	case "POST /api/inbox/check":
		ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
		defer cancel()
		writeJSON(w, http.StatusOK, in.Check(ctx))
	case "POST /api/inbox/files/forward":
		if len(body.IDs) != 1 {
			fail(errors.New("which message's file? Give one id"))
			return
		}
		att, err := in.ForwardFile(r.Context(), body.IDs[0])
		if err != nil {
			fail(err)
			return
		}
		writeJSON(w, http.StatusOK, att)
	case "POST /api/inbox/empty-trash":
		if _, err := in.EmptyTrash(r.Context()); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, in.Status())
	case "POST /api/inbox/drafts":
		d, err := in.SaveDraft(r.Context(), Draft{ID: body.Draft, To: body.To, Cc: body.Cc, Bcc: body.Bcc, Subject: body.Subject, Font: body.Font, FontSize: body.FontSize, Text: body.Text, ReplyTo: body.ReplyTo, Files: attachments(body.Files)})
		if err != nil {
			fail(err)
			return
		}
		writeJSON(w, http.StatusOK, d)
	case "POST /api/inbox/drafts/delete":
		if err := in.DeleteDraft(r.Context(), body.Draft); err != nil {
			fail(err)
			return
		}
		writeJSON(w, http.StatusOK, in.Status())
	case "POST /api/inbox/react":
		result, err := in.React(r.Context(), body.ReactRequest)
		if err != nil {
			fail(err)
			return
		}
		writeJSON(w, http.StatusOK, result)
	case "POST /api/inbox/send":
		result, err := in.Send(r.Context(), body.SendRequest)
		if err != nil {
			fail(err)
			return
		}
		writeJSON(w, http.StatusOK, result)
	default:
		http.NotFound(w, r)
	}
}

// attachments: the files a draft names, by id
func attachments(ids []string) []Attachment {
	out := make([]Attachment, len(ids))
	for i, id := range ids {
		out[i] = Attachment{ID: id}
	}
	return out
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}
