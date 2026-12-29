# NAPS Apprentice Stipend Manager

Part of **Open MSME**, free and open-source tools for micro and small businesses in India and the Philippines
(<https://sreenivas-sadhu-prabhakara.github.io/openmsme/>).

## What it does

A per-apprentice workspace for the National Apprenticeship Promotion Scheme (NAPS):

- **Registers contracts**: the apprentice's portal registration number, the contract registration number and date, the sanctioned trade and duration, the category in the minimum-stipend table, the training dates, whether the contract is under NAPS, and whether this is the apprentice's first apprenticeship training.
- **Records each month**: unauthorised leave days, where the attendance sheet is kept, the stipend the establishment paid, the payment date, mode and UTR or cheque number, and where the payment proof is kept.
- **Computes the money** for each apprentice-month: the prescribed minimum (day by day, at the category's table rate and the apprentice's training year, pro-rated by calendar days), the NAPS government share, and the establishment's own share.
- **Flags incomplete evidence**: for a claim month, every apprentice whose contract covers it is listed, held-back ones first, with each check that holds them back. That includes an apprentice with nothing recorded at all. The claim window (when set) shows the days left.
- **Assembles a claim packet** as CSV. Every row is included and marked ready or held back with the reason. The filename carries the month and DRAFT, never a name or identifier.

The government share under NAPS-2 is paid **by DBT to the apprentice's bank account**. It is not a refund to the establishment, and the tool shows it that way.

## Who it's for

Establishments engaging apprentices under NAPS, and the third-party aggregators (TPAs) and skilling providers who handle their paperwork. A TPA keeps one data file per establishment (`-data`).

## Rules it implements

Checked on 29 December 2026. Every figure is editable under **Rates & rules**, shows its source, and must be confirmed by the operator. Until then, claim months and packets are stamped **DRAFT**. Changing any figure lapses the confirmation and names the recorded months whose minimum it changes. Every figure is in one file: `internal/naps/params.go`.

| Rule | Figure used | Source | Status |
|---|---|---|---|
| Minimum stipend, Apprenticeship Rules 1992 rule 11(1) as substituted by the Apprenticeship (Amendment) Rules 2025, G.S.R. 610(E) of 3 Sep 2025, in force 11 Sep 2025 | Class 5–9: ₹6,800; class 10: ₹8,200; class 12, NSC holder, technician (vocational): ₹9,600; technician / diploma: ₹10,900; graduate / degree: ₹12,300 a month | Gazette text and MSDE letter MSDE-1/3/2024-AT of 11 Sep 2025, enclosed in BOAT (WR) circular of 28 Oct 2025: <https://boatwr.education.gov.in/wp-content/uploads/2023/08/Circular-29-10-2025.pdf> (read 29 Dec 2026) | Read from the Gazette |
| Yearly increase, G.S.R. 610(E) Format-1 enclosure item (3) | +10% in year 2; "further 15 per cent" in year 3, by default applied to the year-2 amount (×1.10×1.15). Switchable to the table amount (×1.25). | Same PDF | **Ambiguous wording: check current rules** |
| Pay-by date, Format-1 enclosure item (12) | Stipend for a month paid on or before the 10th of the next month | Same PDF | Read from the Gazette |
| No deduction for casual or medical leave, Format-1 enclosure item (13) | Only *unauthorised* leave reduces payable days | Same PDF | Read from the Gazette |
| Central share for first-time training only, rule 7D(4) inserted by G.S.R. 610(E) | No government share when the apprentice is not on a first training | Same PDF | Read from the Gazette |
| Contract registered on the portal, rule 14(1) as substituted | Month held back if no contract registration number and date | Same PDF | Read from the Gazette |
| NAPS-2 government share | 25% of the prescribed stipend, up to ₹1,500 per apprentice per month, by DBT | PIB release PRID 2149336 <https://pib.gov.in/PressReleasePage.aspx?PRID=2149336> (could not be opened from here on 29 Dec 2026: HTTP 403); MSDE NAPS page <https://msde.gov.in/schemes-initiatives/apprenticeship-training/naps> | Check current rules |
| NAPS-2 period | Support confirmed only to **30 Sep 2026**; later months show the share as *not confirmed* and do not count it as expected | TeamLease RegTech, 23 Apr 2026 <https://teamleaseregtech.com/updates/article/55625/msde-interim-extension-of-naps-2-scheme> (one secondary source) | **Check the apprenticeship portal** |
| Claim window | Not set (0); you enter the deadline the portal shows | No published window found (search 29 Dec 2026) | User-set |

The tool's own readings, marked as such in the interface:

- part months are pro-rated by calendar days
- the government share for a part month is 25% of that month's pro-rated minimum, rounded down, up to the cap
- the minimum is rounded up to the paisa
- a missing payment reference, proof or attendance reference holds a month back
- cash is flagged

## Install and run

```sh
go build
./naps-apprentice-stipend-reimbursement -addr 127.0.0.1:8080 -data ./naps-data.json
```

Open <http://127.0.0.1:8080>. Go 1.25+, standard library only. Tests: `go test ./...`.

## Data and privacy

Everything is in one JSON file (`-data`), written atomically with mode 0600. Only the operating-system user who runs the tool can read it, along with anyone with administrator rights on the machine or a copy of the file (a backup, for example). It holds apprentices' names, portal registration numbers, contract numbers, stipend amounts and payment references. It holds no Aadhaar or bank account numbers: the tool only records that you checked the account is DBT-ready. Nothing is sent anywhere, and identifiers never appear in exported filenames.

The file is an append-only log. Each entry carries a SHA-256 hash of its content and of the entry before it, under the version tag `naps-entry-v1`. If an entry is edited, or removed from the middle, the tool says which entry breaks and refuses new writes until you restore your backup. The newest entries cut off the end of the file leave no break, so keep a backup and compare its entry count (shown under History & data). An empty, cut-off or unreadable file is refused at start, never opened as an empty register.

## Scope and accuracy: what it does NOT do

- It does not connect to, file on, or scrape the apprenticeship portal.
- The claim packet is **this tool's own working layout, not the portal's prescribed format**. It is defined in one file, `internal/naps/packet.go`. Check every column against the portal's stipend screens before submitting.
- It does not decide what the government pays. It shows what your records support, and it does not make anyone compliant or eligible.
- It does not model NATS (Ministry of Education / BOAT) apprentices, whose central share differs. It also does not model the North-East pilot's extra support, e-KYC status, or penalties, which the Jan Vishwas 2026 amendments may have changed.
- It ships only the 2025 minimum-stipend table. For months before 11 Sep 2025 it says "no table in this tool's data" until you add the earlier table you have checked.
- It does not sync between devices. One machine, one file.

## Licence

MIT. See `LICENSE`.
