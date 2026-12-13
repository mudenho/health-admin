// Presentation only: read the arithmetic already recorded by the frozen Go rules.
export type LedgerComparison = {
  comparison_key: string; status: string; eob_value?: string; bill_value?: string;
  eob_evidence_text?: string; bill_evidence_text?: string;
};
const amount = '(-?\\d+\\.\\d{2})';
const billPattern = new RegExp(`^Derived balance ${amount} = billed ${amount} - \\|adjustments ${amount}\\| - \\|insurance payment ${amount}\\|\\.$`);
const eobPattern = new RegExp(`^Derived patient responsibility ${amount} = allowed ${amount} - plan paid ${amount}\\.$`);
const currency = (value: string) => `${value.startsWith('-') ? '−' : ''}$${value.replace(/^-/, '')}`;
export function ledgerDisplay(c: LedgerComparison) {
  const bill = c.comparison_key === 'bill_ledger_equation';
  if (!bill && c.comparison_key !== 'eob_ledger_equation') return null;
  const reported = bill ? c.bill_value : c.eob_value;
  const evidence = bill ? c.bill_evidence_text : c.eob_evidence_text;
  const match = (bill ? billPattern : eobPattern).exec(evidence || '');
  const available = c.status === 'MATCH' || c.status === 'MISMATCH';
  const derived = available && match ? currency(match[1]) : 'Not available';
  const formula = available && match ? bill
    ? `${currency(match[2])} − ${currency(match[3].replace(/^-/, ''))} − ${currency(match[4].replace(/^-/, ''))} = ${derived}`
    : `${currency(match[2])} − ${currency(match[3])} = ${derived}` : undefined;
  return {
    title: bill ? 'Medical bill internal consistency' : 'EOB internal consistency',
    calculatedLabel: bill ? 'Calculated balance' : 'Calculated responsibility',
    reportedLabel: bill ? 'Reported balance' : 'Reported responsibility',
    calculated: derived,
    reported: reported && /^-?\d+\.\d{2}$/.test(reported) ? currency(reported) : 'Not available',
    formula,
  };
}
