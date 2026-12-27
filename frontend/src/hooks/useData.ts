import { useCallback, useEffect, useRef, useState } from 'react';

export function useData<T>(loader: () => Promise<T>, deps: unknown[]) {
  const [data, setData] = useState<T | null>(null);
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(true);
  const loaderRef = useRef(loader);
  loaderRef.current = loader;
  const reload = useCallback(async () => {
    try {
      const d = await loaderRef.current();
      setData(d); setError('');
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Lỗi không rõ');
    } finally { setLoading(false); }
  }, []);
  useEffect(() => { void reload(); }, [...deps, reload]); // eslint-disable-line react-hooks/exhaustive-deps
  return { data, error, loading, reload };
}
