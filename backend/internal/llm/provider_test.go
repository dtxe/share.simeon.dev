package llm

import (
	"testing"

	"share/backend/internal/imageconverter"
)

func TestReceiptInputAllowsNormalizedImageOutput(t *testing.T) {
	if MaxReceiptImageBytes != imageconverter.MaxOutputBytes {
		t.Fatal("receipt input must accept the image converter's normalized output ceiling")
	}
	image := ReceiptImage{Data: make([]byte, imageconverter.MaxSourceBytes+1), MIMEType: "image/jpeg"}
	if err := ValidateReceiptInput(ReceiptInput{Images: []ReceiptImage{image}}); err != nil {
		t.Fatalf("normalized output above the source upload ceiling rejected: %v", err)
	}
	image.Data = make([]byte, MaxReceiptImageBytes+1)
	if err := ValidateReceiptInput(ReceiptInput{Images: []ReceiptImage{image}}); err == nil {
		t.Fatal("accepted normalized output beyond converter ceiling")
	}
}
