from __future__ import annotations

from pathlib import Path
from reportlab.lib import colors
from reportlab.lib.enums import TA_CENTER, TA_RIGHT
from reportlab.lib.pagesizes import letter
from reportlab.lib.styles import getSampleStyleSheet, ParagraphStyle
from reportlab.lib.units import inch
from reportlab.platypus import SimpleDocTemplate, Paragraph, Spacer, Table, TableStyle, KeepTogether

OUT = Path(__file__).resolve().parents[2] / "apps/api/internal/httpapi/reconciliation_final_test_v1_fixtures"
OUT.mkdir(parents=True, exist_ok=True)

NAVY = colors.HexColor("#17324d")
BLUE = colors.HexColor("#dceaf5")
LIGHT = colors.HexColor("#f5f7fa")
BORDER = colors.HexColor("#b8c4d1")
TEXT = colors.HexColor("#172033")
MUTED = colors.HexColor("#526174")
GREEN = colors.HexColor("#e8f5ee")

styles = getSampleStyleSheet()
styles.add(ParagraphStyle(name="TitleWhite", parent=styles["Title"], fontName="Helvetica-Bold", fontSize=17, leading=20,
                          textColor=colors.white, spaceAfter=0))
styles.add(ParagraphStyle(name="Small", parent=styles["BodyText"], fontName="Helvetica", fontSize=8.5, leading=11,
                          textColor=TEXT))
styles.add(ParagraphStyle(name="SmallMuted", parent=styles["Small"], textColor=MUTED))
styles.add(ParagraphStyle(name="Label", parent=styles["Small"], fontName="Helvetica-Bold"))
styles.add(ParagraphStyle(name="Section", parent=styles["Heading2"], fontName="Helvetica-Bold", fontSize=12, leading=14,
                          textColor=colors.white, spaceBefore=0, spaceAfter=0))
styles.add(ParagraphStyle(name="Amount", parent=styles["Small"], alignment=TA_RIGHT))
styles.add(ParagraphStyle(name="CenterSmall", parent=styles["Small"], alignment=TA_CENTER))

SCENARIOS = {
    "TST-001": {
        "eob": dict(provider="Redwood Dermatology", patient="Julia Price", member="R1001", date="01/12/2026",
                    claim="RD1001", billed="350.00", allowed="210.00", paid="0.00", responsibility="210.00"),
        "bill": dict(provider="Redwood Dermatology", patient="Julia Price", member="R1001", date="01/12/2026",
                     claim="RD1001", billed="350.00", payment="0.00", adjustments="-140.00", balance="210.00"),
        "bill_notes": ["Health plan payment: $0.00", "Contractual adjustment: -$140.00"],
    },
    "TST-002": {
        "eob": dict(provider="Blue Ridge Cardiology", patient="Marcus Young", member="B2002", date="02/03/2026",
                    claim="BR2002", billed="1800.00", allowed="1200.00", paid="900.00", responsibility="300.00"),
        "bill": dict(provider="Blue Ridge Cardiology", patient="Marcus Young", member="B2002", date="02/03/2026",
                     claim="BR2002", billed="1800.00", payment="-900.00", adjustments="-600.00", balance="300.00"),
        "adjustment_lines": [("Contractual write-off", "-450.00"), ("Network discount", "-150.00"),
                             ("Total adjustments", "-600.00")],
    },
    "TST-003": {
        "eob": dict(provider="Green Valley Pediatrics", patient="Nadia Ross", member="G3003", date="03/15/2026",
                    claim="GV3003", billed="640.00", allowed="480.00", paid="380.00", responsibility="100.00"),
        "bill": dict(provider="Green Valley Pediatrics", patient="Nadia Ross", member="G3003", date="03/15/2026",
                     claim="GV3003", billed="640.00", payment="-380.00", adjustments="-160.00", balance="175.00"),
    },
    "TST-004": {
        "eob": dict(provider="Harbor Neurology Associates", patient="Omar Reed", member="H4004", date="04/22/2026",
                    claim="HN4004", billed="1500.00", allowed="1000.00", paid="700.00", responsibility="300.00"),
        "bill": dict(provider="Harbor Neurology Associates", patient="Omar Reed", member="H4004", date="04/22/2026",
                     claim="HN4004", billed="1500.00", payment="-650.00", adjustments="-500.00", balance="350.00"),
    },
    "TST-005": {
        "eob": dict(provider="Northstar Family Clinic", patient="Priya Shah", member="N5005", date="05/10/2026",
                    claim=None, billed="725.50", allowed="500.50", paid="400.25", responsibility="100.25"),
        "bill": dict(provider="Northstar Medical Clinic", patient="Priya Shah", member="N5005", date="05/13/2026",
                     claim=None, billed="725.50", payment="-400.25", adjustments="-225.00", balance="100.25"),
    },
    "TST-006": {
        "eob": dict(provider="Northside Allergy Clinic", patient="Samuel Brooks", member="A6006", date="06/06/2026",
                    claim="NA6006", billed="430.00", allowed=None, paid=None, responsibility=None),
        "bill": dict(provider="Northside Allergy Clinic", patient="Samuel Brooks", member="A6006", date="06/06/2026",
                     claim="NA6006", billed="430.00", payment=None, adjustments=None, balance=None),
    },
    "TST-007": {
        "eob": dict(provider="Sunrise Physical Therapy", patient="Tania Moore", member="S7007", date="07/19/2026",
                    claim="SP7007", billed="980.00", allowed="720.00", paid="520.00", responsibility="200.00"),
        "bill": dict(provider="Sunrise Physical Therapy", patient="Tania Moore", member="S7007", date="07/19/2026",
                     claim="SP7007", billed="980.00", payment="520.00", adjustments="260.00", balance="200.00"),
        "positive_credits": True,
    },
    "TST-008": {
        "eob": dict(provider="Westlake Imaging", patient="Victor Chen", member="W8008", date="08/08/2026",
                    claim="WI8008", billed="1100.00", allowed="750.00", paid="600.00", responsibility="150.00"),
        "bill": dict(provider="Westlake Imaging", patient="Wendy Park", member="W8999", date="09/20/2026",
                     claim="WI8999", billed="1100.00", payment="-600.00", adjustments="-350.00", balance="150.00"),
        "distractor": True,
    },
}


def money(v: str | None) -> str:
    if v is None:
        return ""
    x = float(v)
    sign = "-" if x < 0 else ""
    return f"{sign}${abs(x):,.2f}"


def header_band(title: str, right_lines: list[str]):
    left = Paragraph(title, styles["TitleWhite"])
    right = Paragraph("<br/>".join(right_lines),
                      ParagraphStyle("hdrRight", parent=styles["Small"], textColor=colors.white, alignment=TA_RIGHT,
                                     leading=11))
    t = Table([[left, right]], colWidths=[4.8 * inch, 2.2 * inch], rowHeights=[0.58 * inch])
    t.setStyle(TableStyle([("BACKGROUND", (0, 0), (-1, -1), NAVY), ("VALIGN", (0, 0), (-1, -1), "MIDDLE"),
                           ("LEFTPADDING", (0, 0), (0, 0), 14), ("RIGHTPADDING", (-1, 0), (-1, 0), 14)]))
    return t


def kv_table(rows, widths=(1.05, 2.45, 1.05, 2.45)):
    data = []
    for row in rows:
        cells = []
        for i, v in enumerate(row):
            cells.append(Paragraph(str(v or ""), styles["Label"] if i % 2 == 0 else styles["Small"]))
        data.append(cells)
    t = Table(data, colWidths=[w * inch for w in widths])
    t.setStyle(TableStyle([("GRID", (0, 0), (-1, -1), 0.5, BORDER), ("BACKGROUND", (0, 0), (0, -1), LIGHT),
                           ("BACKGROUND", (2, 0), (2, -1), LIGHT), ("VALIGN", (0, 0), (-1, -1), "MIDDLE"),
                           ("TOPPADDING", (0, 0), (-1, -1), 8), ("BOTTOMPADDING", (0, 0), (-1, -1), 8),
                           ("LEFTPADDING", (0, 0), (-1, -1), 8), ("RIGHTPADDING", (0, 0), (-1, -1), 8)]))
    return t


def section_header(text):
    t = Table([[Paragraph(text, styles["Section"])]], colWidths=[7 * inch], rowHeights=[0.34 * inch])
    t.setStyle(TableStyle([("BACKGROUND", (0, 0), (-1, -1), NAVY), ("VALIGN", (0, 0), (-1, -1), "MIDDLE"),
                           ("LEFTPADDING", (0, 0), (-1, -1), 9)]))
    return t


def footer(canvas, doc):
    canvas.saveState()
    canvas.setFillColor(MUTED)
    canvas.setFont("Helvetica", 7.5)
    canvas.drawString(0.65 * inch, 0.35 * inch, "Synthetic held-out research fixture - no real patient information")
    canvas.drawRightString(7.85 * inch, 0.35 * inch, f"Page {doc.page}")
    canvas.restoreState()


def make_eob(path: Path, key: str, d: dict, variant: int):
    doc = SimpleDocTemplate(str(path), pagesize=letter, leftMargin=0.65 * inch, rightMargin=0.65 * inch,
                            topMargin=0.55 * inch, bottomMargin=0.55 * inch)
    story = [header_band("Explanation of Benefits", ["Health plan claim statement", f"Research case {key}"]),
             Spacer(1, 0.18 * inch)]
    story.append(Paragraph(
        "<b>This is not a bill.</b> This document describes how the health plan processed services for this member.",
        styles["Small"]))
    story.append(Spacer(1, 0.16 * inch))
    claim = d.get("claim") or ""
    if variant % 2:
        story.append(kv_table(
            [["Member", d["patient"], "Member ID", d["member"]], ["Provider", d["provider"], "Service date", d["date"]],
             ["Claim number", claim, "Claim status", "Processed"]]))
        story.append(Spacer(1, 0.22 * inch))
    else:
        story.append(section_header("Claim details"));
        story.append(Spacer(1, 0.04 * inch))
        rows = [["Patient / member", d["patient"]], ["Member identifier", d["member"]],
                ["Rendering provider", d["provider"]], ["Date of service", d["date"]]]
        if claim: rows.append(["Claim reference", claim])
        t = Table([[Paragraph(a, styles["Label"]), Paragraph(b, styles["Small"])] for a, b in rows],
                  colWidths=[2 * inch, 5 * inch])
        t.setStyle(TableStyle([("GRID", (0, 0), (-1, -1), 0.5, BORDER), ("BACKGROUND", (0, 0), (0, -1), LIGHT),
                               ("TOPPADDING", (0, 0), (-1, -1), 7), ("BOTTOMPADDING", (0, 0), (-1, -1), 7),
                               ("LEFTPADDING", (0, 0), (-1, -1), 8)]));
        story.append(t);
        story.append(Spacer(1, 0.2 * inch))
    story.append(section_header("Benefit summary"));
    story.append(Spacer(1, 0.04 * inch))
    summary = []
    for label, val in [("Total amount billed", d["billed"]), ("Plan allowed amount", d.get("allowed")),
                       ("Paid by your plan", d.get("paid")), ("Patient responsibility", d.get("responsibility"))]:
        if val is not None: summary.append([Paragraph(label, styles["Small"]), Paragraph(money(val), styles["Amount"])])
    t = Table(summary, colWidths=[4.75 * inch, 2.25 * inch]);
    t.setStyle(TableStyle([("GRID", (0, 0), (-1, -1), 0.5, BORDER), ("BACKGROUND", (0, 0), (-1, -1), colors.white),
                           ("TOPPADDING", (0, 0), (-1, -1), 8), ("BOTTOMPADDING", (0, 0), (-1, -1), 8),
                           ("LEFTPADDING", (0, 0), (-1, -1), 8), ("RIGHTPADDING", (0, 0), (-1, -1), 8)]));
    story.append(t)
    if d.get("allowed") is None:
        story.append(Spacer(1, 0.14 * inch));
        story.append(Paragraph("Financial adjudication details are not yet available on this interim EOB.",
                               styles["SmallMuted"]))
    story.append(Spacer(1, 0.28 * inch));
    story.append(Paragraph(
        "Keep this EOB for your records. Contact the health plan if you have questions about claim processing.",
        styles["SmallMuted"]))
    doc.build(story, onFirstPage=footer, onLaterPages=footer)


def make_bill(path: Path, key: str, d: dict, variant: int, meta: dict):
    doc = SimpleDocTemplate(str(path), pagesize=letter, leftMargin=0.65 * inch, rightMargin=0.65 * inch,
                            topMargin=0.55 * inch, bottomMargin=0.55 * inch)
    story = [header_band("Patient Statement", [d["provider"], f"Research case {key}"]), Spacer(1, 0.18 * inch)]
    story.append(
        Paragraph("Provider billing statement. Amounts shown as credits reduce the amount owed.", styles["Small"]))
    story.append(Spacer(1, 0.16 * inch))
    claim = d.get("claim") or ""
    if variant % 2:
        story.append(kv_table([["Patient", d["patient"], "Member ID", d["member"]],
                               ["Provider", d["provider"], "Service date", d["date"]],
                               ["Claim / reference", claim, "Statement status", "Current"]]))
    else:
        rows = [["Patient", d["patient"]], ["Member ID", d["member"]], ["Provider", d["provider"]],
                ["Service date", d["date"]]]
        if claim: rows.append(["Claim / reference", claim])
        t = Table([[Paragraph(a, styles["Label"]), Paragraph(b, styles["Small"])] for a, b in rows],
                  colWidths=[1.7 * inch, 5.3 * inch]);
        t.setStyle(TableStyle([("GRID", (0, 0), (-1, -1), 0.5, BORDER), ("BACKGROUND", (0, 0), (0, -1), LIGHT),
                               ("TOPPADDING", (0, 0), (-1, -1), 7), ("BOTTOMPADDING", (0, 0), (-1, -1), 7),
                               ("LEFTPADDING", (0, 0), (-1, -1), 8)]));
        story.append(t)
    story.append(Spacer(1, 0.22 * inch));
    story.append(section_header("Account activity"));
    story.append(Spacer(1, 0.04 * inch))
    ledger = [[Paragraph("Description", styles["Label"]), Paragraph("Amount", styles["Label"])],
              [Paragraph("Total charges", styles["Small"]), Paragraph(money(d["billed"]), styles["Amount"])]]
    if meta.get("adjustment_lines"):
        for label, val in meta["adjustment_lines"]: ledger.append(
            [Paragraph(label, styles["Small"]), Paragraph(money(val), styles["Amount"])])
    elif d.get("adjustments") is not None:
        adj_label = "Contractual adjustment"
        if meta.get("positive_credits"): adj_label = "Contractual reduction (credit)"
        ledger.append([Paragraph(adj_label, styles["Small"]), Paragraph(money(d["adjustments"]), styles["Amount"])])
    if d.get("payment") is not None:
        pay_label = "Insurance payment"
        if meta.get("positive_credits"): pay_label = "Insurance payment credit"
        ledger.append([Paragraph(pay_label, styles["Small"]), Paragraph(money(d["payment"]), styles["Amount"])])
    if d.get("balance") is not None:
        ledger.append([Paragraph("Balance due", styles["Label"]), Paragraph(money(d["balance"]),
                                                                            ParagraphStyle("AmtBold",
                                                                                           parent=styles["Amount"],
                                                                                           fontName="Helvetica-Bold"))])
    t = Table(ledger, colWidths=[5.2 * inch, 1.8 * inch]);
    t.setStyle(TableStyle([("GRID", (0, 0), (-1, -1), 0.5, BORDER), ("BACKGROUND", (0, 0), (-1, 0), BLUE),
                           ("TOPPADDING", (0, 0), (-1, -1), 8), ("BOTTOMPADDING", (0, 0), (-1, -1), 8),
                           ("LEFTPADDING", (0, 0), (-1, -1), 8), ("RIGHTPADDING", (0, 0), (-1, -1), 8)]));
    story.append(t)
    if d.get("balance") is None:
        story.append(Spacer(1, 0.14 * inch));
        story.append(
            Paragraph("Insurance processing is pending. A final balance has not been determined on this statement.",
                      styles["SmallMuted"]))
    story.append(Spacer(1, 0.28 * inch));
    story.append(Paragraph("This synthetic statement is for research evaluation only. Do not submit payment.",
                           styles["SmallMuted"]))
    doc.build(story, onFirstPage=footer, onLaterPages=footer)


def main():
    for idx, (key, meta) in enumerate(SCENARIOS.items(), start=1):
        make_eob(OUT / f"{key.lower()}-eob.pdf", key, meta["eob"], idx)
        bill_suffix = "distractor-bill" if meta.get("distractor") else "bill"
        make_bill(OUT / f"{key.lower()}-{bill_suffix}.pdf", key, meta["bill"], idx, meta)
    print(f"Generated {len(SCENARIOS) * 2} PDF fixtures in {OUT}")


if __name__ == "__main__":
    main()
