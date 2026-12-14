// Package receipt renders a paid invoice into a PDF receipt, the file attached
// to the payment-confirmation email (as other systems do). It depends only on
// domain types and a small Brand, so it has no knowledge of HTTP or the DB.
package receipt

import (
	"bytes"
	"fmt"
	"strings"
	"time"

	"github.com/go-pdf/fpdf"

	"github.com/Elissa-DI/tavola/internal/domain"
)

// Brand is the venue/business identity printed on the receipt header and footer.
type Brand struct {
	Name         string
	Location     string
	Website      string
	SupportEmail string
}

// Input is everything needed to render one receipt.
type Input struct {
	Brand    Brand
	Invoice  domain.Invoice
	Items    []domain.InvoiceItem
	Payments []domain.Payment
}

// Generate renders the receipt and returns the PDF bytes.
func Generate(in Input) ([]byte, error) {
	const (
		marginX  = 15.0
		pageW    = 210.0 // A4 portrait width in mm
		contentW = pageW - 2*marginX
	)
	inv := in.Invoice
	cur := inv.Currency
	if cur == "" {
		cur = "USD"
	}

	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetMargins(marginX, 15, marginX)
	pdf.AddPage()

	dark := func() { pdf.SetTextColor(17, 24, 39) }
	muted := func() { pdf.SetTextColor(107, 114, 128) }

	// Header: business identity (left) and "RECEIPT" (right).
	pdf.SetFont("Arial", "B", 20)
	dark()
	pdf.CellFormat(contentW*0.6, 10, tr(in.Brand.Name), "", 0, "L", false, 0, "")
	pdf.SetFont("Arial", "B", 20)
	pdf.CellFormat(contentW*0.4, 10, "RECEIPT", "", 1, "R", false, 0, "")

	pdf.SetFont("Arial", "", 10)
	muted()
	var sub []string
	if in.Brand.Location != "" {
		sub = append(sub, in.Brand.Location)
	}
	if in.Brand.Website != "" {
		sub = append(sub, in.Brand.Website)
	}
	if in.Brand.SupportEmail != "" {
		sub = append(sub, in.Brand.SupportEmail)
	}
	pdf.CellFormat(contentW*0.6, 6, tr(strings.Join(sub, "  |  ")), "", 0, "L", false, 0, "")
	pdf.CellFormat(contentW*0.4, 6, tr("No. "+inv.Number), "", 1, "R", false, 0, "")

	pdf.Ln(4)
	pdf.SetDrawColor(229, 231, 235)
	y := pdf.GetY()
	pdf.Line(marginX, y, pageW-marginX, y)
	pdf.Ln(6)

	// Meta: dates, guest, status.
	issued := inv.IssuedAt
	if issued.IsZero() {
		issued = time.Now()
	}
	pdf.SetFont("Arial", "", 10)
	metaRow := func(label, value string) {
		if value == "" {
			return
		}
		muted()
		pdf.CellFormat(35, 6, tr(label), "", 0, "L", false, 0, "")
		dark()
		pdf.CellFormat(contentW-35, 6, tr(value), "", 1, "L", false, 0, "")
	}
	metaRow("Issued", issued.Format("2006-01-02 15:04"))
	if inv.PaidAt != nil {
		metaRow("Paid", inv.PaidAt.Format("2006-01-02 15:04"))
	}
	if inv.GuestName != "" {
		metaRow("Billed to", inv.GuestName)
	}
	if inv.GuestEmail != "" {
		metaRow("Email", inv.GuestEmail)
	}
	metaRow("Status", strings.ToUpper(string(inv.Status)))
	pdf.Ln(4)

	// Items table header.
	pdf.SetFont("Arial", "B", 10)
	pdf.SetFillColor(243, 244, 246)
	dark()
	const (
		wDesc = contentW - 20 - 30 - 30
		wQty  = 20.0
		wUnit = 30.0
		wAmt  = 30.0
	)
	pdf.CellFormat(wDesc, 8, tr("Description"), "", 0, "L", true, 0, "")
	pdf.CellFormat(wQty, 8, tr("Qty"), "", 0, "C", true, 0, "")
	pdf.CellFormat(wUnit, 8, tr("Unit"), "", 0, "R", true, 0, "")
	pdf.CellFormat(wAmt, 8, tr("Amount"), "", 1, "R", true, 0, "")

	// Item rows.
	pdf.SetFont("Arial", "", 10)
	for _, it := range in.Items {
		lines := pdf.SplitLines([]byte(tr(it.Description)), wDesc)
		rowH := float64(len(lines)) * 5
		if rowH < 7 {
			rowH = 7
		}
		x, ry := pdf.GetX(), pdf.GetY()
		dark()
		pdf.MultiCell(wDesc, 5, tr(it.Description), "", "L", false)
		pdf.SetXY(x+wDesc, ry)
		pdf.CellFormat(wQty, rowH, fmt.Sprintf("%d", it.Quantity), "", 0, "C", false, 0, "")
		pdf.CellFormat(wUnit, rowH, money(it.UnitPriceCents, cur), "", 0, "R", false, 0, "")
		pdf.CellFormat(wAmt, rowH, money(it.LineTotalCents, cur), "", 1, "R", false, 0, "")
		pdf.SetDrawColor(243, 244, 246)
		yy := pdf.GetY()
		pdf.Line(marginX, yy, pageW-marginX, yy)
	}
	pdf.Ln(3)

	// Totals block (right-aligned).
	totalRow := func(label string, cents int64, bold bool) {
		style := ""
		if bold {
			style = "B"
		}
		pdf.SetFont("Arial", style, 10)
		pdf.CellFormat(contentW-wUnit-wAmt, 7, "", "", 0, "L", false, 0, "")
		if bold {
			dark()
		} else {
			muted()
		}
		pdf.CellFormat(wUnit, 7, tr(label), "", 0, "R", false, 0, "")
		dark()
		pdf.CellFormat(wAmt, 7, money(cents, cur), "", 1, "R", false, 0, "")
	}
	totalRow("Subtotal", inv.SubtotalCents, false)
	if inv.TaxCents != 0 {
		totalRow("Tax", inv.TaxCents, false)
	}
	if inv.TipCents != 0 {
		totalRow("Tip", inv.TipCents, false)
	}
	if inv.DiscountCents != 0 {
		totalRow("Discount", -inv.DiscountCents, false)
	}
	totalRow("Total", inv.TotalCents, true)
	totalRow("Paid", inv.AmountPaidCents, false)
	if bal := inv.BalanceCents(); bal > 0 {
		totalRow("Balance due", bal, true)
	}

	// Payments breakdown.
	if len(in.Payments) > 0 {
		pdf.Ln(6)
		pdf.SetFont("Arial", "B", 10)
		dark()
		pdf.CellFormat(contentW, 6, tr("Payments"), "", 1, "L", false, 0, "")
		pdf.SetFont("Arial", "", 9)
		for _, p := range in.Payments {
			muted()
			when := p.CreatedAt.Format("2006-01-02 15:04")
			label := fmt.Sprintf("%s  -  %s via %s  (%s)", when, string(p.Method), p.Provider, string(p.Status))
			pdf.CellFormat(contentW-wAmt, 5, tr(label), "", 0, "L", false, 0, "")
			dark()
			pdf.CellFormat(wAmt, 5, money(p.AmountCents, cur), "", 1, "R", false, 0, "")
		}
	}

	// Footer.
	pdf.SetY(-24)
	pdf.SetDrawColor(229, 231, 235)
	fy := pdf.GetY()
	pdf.Line(marginX, fy, pageW-marginX, fy)
	pdf.Ln(3)
	pdf.SetFont("Arial", "", 9)
	muted()
	thanks := "Thank you for your visit."
	if in.Brand.Name != "" {
		thanks = "Thank you for your visit to " + in.Brand.Name + "."
	}
	pdf.CellFormat(contentW, 5, tr(thanks), "", 1, "C", false, 0, "")
	pdf.CellFormat(contentW, 5, tr("This receipt was generated automatically and is valid without a signature."), "", 1, "C", false, 0, "")

	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// money formats integer minor units as "USD 12.34".
func money(cents int64, currency string) string {
	neg := cents < 0
	if neg {
		cents = -cents
	}
	s := fmt.Sprintf("%s %d.%02d", currency, cents/100, cents%100)
	if neg {
		return "-" + s
	}
	return s
}

// tr maps a UTF-8 string to the Latin-1 subset fpdf's core fonts render,
// replacing anything outside it so a stray character never corrupts the file.
func tr(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r <= 0xFF {
			b.WriteRune(r)
		} else {
			b.WriteRune('?')
		}
	}
	return b.String()
}
