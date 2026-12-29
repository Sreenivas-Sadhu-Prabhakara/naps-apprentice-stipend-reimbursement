package naps

import (
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// This file is the only place the claim packet's layout is defined.
//
// It is THIS TOOL'S OWN WORKING LAYOUT. No prescribed field layout for the
// portal's stipend claim was found, so the packet gathers what a claim month
// rests on — who, which contract, which days, what was due, what was paid,
// when and with what proof — in the tool's own columns. Check it against the
// Stipend screens of the apprenticeship portal before you submit anything.

// PacketNotice is printed at the top of the file and on the screen.
const PacketNotice = "Working layout of this tool, not the portal's prescribed format: check every column against the portal's stipend screens before submitting."

// PacketColumns are the packet's columns, in order.
var PacketColumns = []string{
	"status", "held back because",
	"apprentice registration no", "name", "contract registration no", "trade", "category",
	"month", "contract days", "unauthorised leave days", "payable days", "training year",
	"prescribed minimum (Rs)", "government share (Rs)", "government share status",
	"establishment share due (Rs)", "paid by establishment (Rs)", "paid on", "due by",
	"mode", "payment reference", "payment proof kept at", "attendance kept at", "entry",
}

// PacketFilename carries the month and the draft state, never a name or an
// identifier of any apprentice.
func PacketFilename(c ClaimMonth) string {
	if c.Draft {
		return "naps-claim-" + c.Month + "-DRAFT.csv"
	}
	return "naps-claim-" + c.Month + ".csv"
}

// WritePacket writes every row of the month, held-back rows included and
// marked, so nobody drops out of the packet without a word.
func WritePacket(w io.Writer, c ClaimMonth) error {
	out := csv.NewWriter(w)
	head := []string{"# " + PacketNotice}
	if c.Draft {
		head = []string{"# DRAFT: the statutory figures have not been confirmed by the operator (figures " + c.Fingerprint + "). " + PacketNotice}
	}
	lines := [][]string{
		head,
		{fmt.Sprintf("# month %s: %d ready, %d held back; government share expected Rs %s, held back Rs %s, not confirmed (past scheme end) Rs %s",
			c.Month, c.Ready, c.HeldBack, c.GovExpected.Rupees(), c.GovHeld.Rupees(), c.GovUnconfirmed.Rupees())},
		{"# the government share is paid by DBT to each apprentice's bank account, not to the establishment"},
		PacketColumns,
	}
	for _, line := range lines {
		if err := out.Write(line); err != nil {
			return err
		}
	}
	for _, a := range c.Rows {
		status := "ready"
		var why []string
		for _, ch := range a.Checks {
			if ch.Block && !ch.OK {
				why = append(why, ch.Label+" ("+ch.Detail+")")
			}
		}
		if !a.Complete {
			status = "held back"
		}
		years := make([]string, len(a.TrainingYears))
		for i, y := range a.TrainingYears {
			years[i] = strconv.Itoa(y)
		}
		row := []string{
			status, strings.Join(why, "; "),
			safeCell(a.ApprenticeID), safeCell(a.Name), safeCell(a.ContractNo), safeCell(a.Trade), string(a.Category),
			a.Month, strconv.Itoa(a.ContractDays), strconv.Itoa(a.Unauthorised), strconv.Itoa(a.PayableDays), strings.Join(years, "+"),
			a.Minimum.Rupees(), a.GovShare.Rupees(), a.GovStatus,
			a.EstablishmentDue.Rupees(), a.Paid.Rupees(), a.PaidOn, a.PayBy,
			a.Mode, safeCell(a.PaymentRef), safeCell(a.ProofRef), safeCell(a.Attendance), strconv.Itoa(a.RecordSeq),
		}
		if err := out.Write(row); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}

// safeCell stops a spreadsheet from running typed text as a formula.
func safeCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}
