import { useId, type ReactNode } from "react";

export interface DataTableColumn<T> {
  key: string;
  header: ReactNode;
  labelText?: string;
  render: (row: T, index: number) => ReactNode;
  isRowHeader?: boolean;
  cellClassName?: string;
  headerClassName?: string;
  sortDirection?: "ascending" | "descending" | "none";
  onSort?: () => void;
}

export interface DataTableProps<T> {
  caption: string;
  columns: readonly DataTableColumn<T>[];
  rows: readonly T[];
  rowKey: (row: T, index: number) => string;
  emptyMessage?: string;
  responsiveStack?: boolean;
  statusMessage?: string;
  className?: string;
}

export function DataTable<T>({
  caption,
  columns,
  rows,
  rowKey,
  emptyMessage = "Aucune donnée disponible.",
  responsiveStack = false,
  statusMessage,
  className,
}: DataTableProps<T>) {
  const captionId = useId();

  return (
    <div className="stack gap-2">
      {statusMessage && (
        <div className="sr-only" role="status">
          {statusMessage}
        </div>
      )}
      <div
        className="table-wrap"
        tabIndex={0}
        role="region"
        aria-labelledby={captionId}
      >
        <table
          className={`data-table${responsiveStack ? " data-table--responsive" : ""}${className ? ` ${className}` : ""}`}
        >
          <caption id={captionId}>{caption}</caption>
          <thead>
            <tr>
              {columns.map((col) => (
                <th
                  key={col.key}
                  scope="col"
                  className={col.headerClassName}
                  aria-sort={col.sortDirection}
                >
                  {col.onSort ? (
                    <button
                      type="button"
                      className="btn btn--ghost btn--sm"
                      onClick={col.onSort}
                    >
                      {col.header}
                    </button>
                  ) : (
                    col.header
                  )}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {rows.length === 0 ? (
              <tr>
                <td colSpan={columns.length} className="text-muted">
                  {emptyMessage}
                </td>
              </tr>
            ) : (
              rows.map((row, idx) => (
                <tr key={rowKey(row, idx)}>
                  {columns.map((col) => {
                    const dataLabel =
                      col.labelText ??
                      (typeof col.header === "string" ? col.header : col.key);
                    if (col.isRowHeader) {
                      return (
                        <th
                          key={col.key}
                          scope="row"
                          className={col.cellClassName}
                          data-label={dataLabel}
                        >
                          {col.render(row, idx)}
                        </th>
                      );
                    }
                    return (
                      <td
                        key={col.key}
                        className={col.cellClassName}
                        data-label={dataLabel}
                      >
                        {col.render(row, idx)}
                      </td>
                    );
                  })}
                </tr>
              ))
            )}
          </tbody>
        </table>
      </div>
    </div>
  );
}
