import {ChevronFirst, ChevronLast, ChevronLeft, ChevronRight} from "lucide-react";

function pageNumbers(page: number, pageCount: number) {
  if (pageCount <= 5) return Array.from({length: pageCount}, (_, index) => index + 1);
  const start = Math.max(2, Math.min(page - 1, pageCount - 3));
  return [1, ...Array.from({length: 3}, (_, index) => start + index), pageCount];
}

export function Pagination({page, pageCount, pending, onChange}: {
  page: number;
  pageCount: number;
  pending: boolean;
  onChange: (page: number) => void;
}) {
  if (pageCount <= 1) return null;
  const pages = pageNumbers(page, pageCount);
  const jumps = [
    {label: "First page", target: 1, icon: ChevronFirst, edge: page === 1},
    {label: "Previous page", target: page - 1, icon: ChevronLeft, edge: page === 1},
    {label: "Next page", target: page + 1, icon: ChevronRight, edge: page === pageCount},
    {label: "Last page", target: pageCount, icon: ChevronLast, edge: page === pageCount},
  ];

  function jump({label, target, icon: Icon, edge}: typeof jumps[number]) {
    return <button key={label} type="button" className="pagination-button" aria-label={label}
      aria-disabled={pending || edge} onClick={() => {if (!pending && !edge) onChange(target);}}>
      <Icon size={17} aria-hidden="true"/>
    </button>;
  }

  return <nav className="history-pagination" aria-label="Execution history pagination">
    {jumps.slice(0, 2).map(jump)}
    <div className="pagination-pages">
      {pages.map((number, index) => <div key={number} className="pagination-step">
        {index > 0 && number > pages[index - 1] + 1 && <span className="pagination-gap" aria-hidden="true">…</span>}
        <button type="button" className="pagination-button" aria-label={"Page " + number}
          aria-current={number === page ? "page" : undefined} aria-disabled={pending || undefined}
          onClick={() => {if (!pending && number !== page) onChange(number);}}>
          {number}
        </button>
      </div>)}
    </div>
    <span className="pagination-compact">Page {page} of {pageCount}</span>
    {jumps.slice(2).map(jump)}
  </nav>;
}
