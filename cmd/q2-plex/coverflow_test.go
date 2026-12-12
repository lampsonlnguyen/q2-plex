package main

import (
	"fmt"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/lampsonlnguyen/q2-plex/internal/plex"
	"github.com/lampsonlnguyen/q2-plex/internal/q2spot"
)

func browseServer(t *testing.T) *app {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path == "/photo/:/transcode" {
			if q.Get("width") != "128" || q.Get("height") != "128" {
				t.Errorf("thumbnail size %s", r.URL)
			}
			jpeg.Encode(w, image.NewRGBA(image.Rect(0, 0, 128, 128)), nil)
			return
		}
		if r.URL.Path != "/library/sections/7/all" {
			t.Errorf("wrong endpoint %s", r.URL)
		}
		off, _ := strconv.Atoi(q.Get("X-Plex-Container-Start"))
		size, _ := strconv.Atoi(q.Get("X-Plex-Container-Size"))
		kind, total := "album", 154
		if q.Get("type") == "8" {
			kind, total = "artist", 1007
			if q.Get("sort") != "titleSort:asc" {
				t.Error("missing sort")
			}
		} else if q.Get("artist.id") == "42" {
			total = 1
		}
		fmt.Fprintf(w, `{"MediaContainer":{"totalSize":%d,"Metadata":[`, total)
		// Simulate a server that caps responses below the requested size.
		for i := off; i < min(total, off+size, off+20); i++ {
			if i > off {
				fmt.Fprint(w, ",")
			}
			fmt.Fprintf(w, `{"type":"%s","ratingKey":"%d","title":"Item %d","parentTitle":"Singer","thumb":"/library/metadata/1/thumb/22"}`, kind, i+1, i)
		}
		fmt.Fprint(w, "]}}")
	}))
	t.Cleanup(srv.Close)
	c, err := plex.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c.State.ServerURL = srv.URL
	c.State.LibraryID = "7"
	c.State.Token = "signed"
	return &app{client: c, caps: map[string]bool{"covers": true, "pages": true, "window": true}}
}

func TestBrowseAllWindows(t *testing.T) {
	a := browseServer(t)
	for _, tc := range []struct {
		op, msg     string
		total, span int
	}{{"artists", "pages", 1007, 490}, {"albums", "covers", 154, 75}} {
		req := q2spot.Request{Op: tc.op}
		seen, parts := 0, 0
		for {
			r := a.handle(req)
			parts++
			if r.Message != tc.msg || parts > 10 || len(r.Rows) > 50 || len(r.Rows) == 0 {
				t.Fatalf("%s at %d: %+v", tc.op, seen, r)
			}
			next := r.Cursor
			if seen > 0 && seen%tc.span == 0 && r.Rows[0].URI != "prev" {
				t.Fatal("missing prev")
			}
			for _, row := range r.Rows {
				switch row.URI {
				case "prev":
					if row.Context != strconv.Itoa(seen-tc.span) {
						t.Fatalf("wrong previous page %+v", row)
					}
				case "next":
					if next != "" || row.Context != strconv.Itoa(seen) || seen%tc.span != 0 {
						t.Fatalf("wrong next page %+v", row)
					}
					next = row.Context
					parts = 0
				default:
					seen++
					if row.Context != strconv.Itoa(seen) || row.Kind != "list" {
						t.Fatalf("expected item %d got %+v", seen, row)
					}
				}
			}
			if next == "" {
				break
			}
			req.Args = []string{next}
		}
		if seen != tc.total {
			t.Fatalf("saw %d of %d", seen, tc.total)
		}
	}
}

func TestArtistCoverAndLegacyList(t *testing.T) {
	a := browseServer(t)
	req := q2spot.Request{ID: "1", Op: "artist", Args: []string{"42"}}
	caps := a.caps
	a.caps = nil
	if r := a.handle(req); r.Message != "" || len(r.Rows) != 1 {
		t.Fatalf("legacy %+v", r)
	}
	a.caps = caps
	var err error
	a.art, err = newArtworkCache(t.TempDir(), a.caps)
	if err != nil {
		t.Fatal(err)
	}
	defer close(a.art.jobs)
	r := a.handle(req)
	if !strings.Contains(string(r.Encode("1")), "1\tok\tcovers\t\nlist\talbum\tItem 0\tSinger\t1\t\n") {
		t.Fatalf("%+v", r)
	}
	if _, err := os.Stat(a.art.path(artKey(r.Rows[0]))); err != nil {
		t.Fatal(err)
	}
}
