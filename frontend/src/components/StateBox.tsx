export function StateBox({ loading, error, empty }: { loading: boolean; error: string; empty?: string }) {
  if (error) return <div className="banner banner-err" role="alert">{error}</div>;
  if (loading) return <div className="skeleton" aria-label="Đang tải"><div /><div /><div /></div>;
  if (empty) return <div className="empty">{empty}</div>;
  return null;
}
