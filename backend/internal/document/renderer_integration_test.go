package document

import (
	"bytes"
	"context"
	"fmt"
	"image/jpeg"
	"os"
	"strings"
	"testing"
	"time"
)

// Exercise the actual hardened image, including Poppler policy, fonts and
// read-only filesystem, not merely fake command-runner arguments.
func TestHardenedRendererStandardFontPDF(t *testing.T) {
	url := os.Getenv("DOCUMENT_RENDERER_TEST_URL")
	if url == "" {
		t.Skip("set DOCUMENT_RENDERER_TEST_URL to a disposable hardened renderer")
	}
	client := NewClient(url, 30*time.Second)
	for _, count := range []int{1, 5} {
		pages, err := client.Render(context.Background(), standardFontPDF(count))
		if err != nil || len(pages) != count {
			t.Fatalf("standard-font PDF (%d pages): pages=%d err=%v", count, len(pages), err)
		}
		image, err := jpeg.Decode(bytes.NewReader(pages[0]))
		if err != nil {
			t.Fatal(err)
		}
		// Missing Helvetica substitution must not silently yield a blank page.
		dark := 0
		for y := image.Bounds().Min.Y; y < image.Bounds().Max.Y; y += 3 {
			for x := image.Bounds().Min.X; x < image.Bounds().Max.X; x += 3 {
				r, g, b, _ := image.At(x, y).RGBA()
				if r+g+b < 3*32768 {
					dark++
				}
			}
		}
		if dark < 100 {
			t.Fatalf("receipt text not rendered: dark samples=%d", dark)
		}
	}
	for _, input := range [][]byte{standardFontPDF(6), []byte("%PDF-1.4\ncorrupt")} {
		if _, err := client.Render(context.Background(), input); err == nil {
			t.Fatal("accepted an over-page-limit or corrupt PDF")
		}
	}
}

func standardFontPDF(pages int) []byte {
	font := 3 + 2*pages
	kids := make([]string, pages)
	for i := range kids {
		kids[i] = fmt.Sprintf("%d 0 R", 3+2*i)
	}
	objects := []string{"<< /Type /Catalog /Pages 2 0 R >>", fmt.Sprintf("<< /Type /Pages /Count %d /Kids [%s] >>", pages, strings.Join(kids, " "))}
	for i := range pages {
		objects = append(objects, fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 200] /Resources << /Font << /F1 %d 0 R >> >> /Contents %d 0 R >>", font, 4+2*i))
		text := fmt.Sprintf("BT /F1 16 Tf 20 160 Td (Receipt page %d: Lunch $12.34) Tj ET", i+1)
		objects = append(objects, fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(text), text))
	}
	objects = append(objects, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	var out bytes.Buffer
	out.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objects))
	for i, object := range objects {
		offsets[i] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", i+1, object)
	}
	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, offset := range offsets {
		fmt.Fprintf(&out, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xref)
	return out.Bytes()
}
