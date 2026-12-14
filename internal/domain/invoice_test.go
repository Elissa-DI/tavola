package domain

import "testing"

func TestInvoiceComputeTotal(t *testing.T) {
	cases := []struct {
		name                         string
		subtotal, tax, tip, discount int64
		want                         int64
	}{
		{"subtotal only", 1000, 0, 0, 0, 1000},
		{"with tax and tip", 1000, 180, 150, 0, 1330},
		{"with discount", 1000, 0, 0, 250, 750},
		{"discount larger than bill clamps to zero", 1000, 0, 0, 5000, 0},
		{"all components", 2000, 360, 300, 100, 2560},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			inv := Invoice{SubtotalCents: c.subtotal, TaxCents: c.tax, TipCents: c.tip, DiscountCents: c.discount}
			inv.ComputeTotal()
			if inv.TotalCents != c.want {
				t.Fatalf("total = %d, want %d", inv.TotalCents, c.want)
			}
		})
	}
}

func TestInvoiceBalanceAndFullyPaid(t *testing.T) {
	inv := Invoice{TotalCents: 1000}
	if inv.BalanceCents() != 1000 || inv.FullyPaid() {
		t.Fatalf("fresh invoice: balance=%d fullyPaid=%v", inv.BalanceCents(), inv.FullyPaid())
	}
	inv.AmountPaidCents = 400 // partial (split) payment
	if inv.BalanceCents() != 600 || inv.FullyPaid() {
		t.Fatalf("partial: balance=%d fullyPaid=%v", inv.BalanceCents(), inv.FullyPaid())
	}
	inv.AmountPaidCents = 1000
	if inv.BalanceCents() != 0 || !inv.FullyPaid() {
		t.Fatalf("settled: balance=%d fullyPaid=%v", inv.BalanceCents(), inv.FullyPaid())
	}
	// Overpayment never yields a negative balance.
	inv.AmountPaidCents = 1200
	if inv.BalanceCents() != 0 {
		t.Fatalf("overpaid balance = %d, want 0", inv.BalanceCents())
	}
}

func TestInvoiceStatusPayable(t *testing.T) {
	payable := map[InvoiceStatus]bool{
		InvoiceDraft: true, InvoiceOpen: true,
		InvoicePaid: false, InvoiceVoid: false, InvoiceRefunded: false,
	}
	for st, want := range payable {
		if st.Payable() != want {
			t.Errorf("%s.Payable() = %v, want %v", st, st.Payable(), want)
		}
	}
}

func TestValidPaymentMethod(t *testing.T) {
	for _, m := range []PaymentMethod{MethodCash, MethodCard, MethodMobileMoney, MethodBankTransfer, MethodOther} {
		if !ValidPaymentMethod(m) {
			t.Errorf("%s should be valid", m)
		}
	}
	if ValidPaymentMethod("crypto") {
		t.Error("unknown method should be invalid")
	}
}
