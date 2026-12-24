import { useState } from 'react';
import { ApiError } from '../api/client';
import { showToast } from '../components/toast';
import { haptic } from '../utils/telegram';

/** Виконує одну зміну за раз: повторне натискання під час запиту нічого не робить. */
export function useAction() {
  const [busy, setBusy] = useState(false);
  const run = async (act: () => Promise<void>, done?: string) => {
    if (busy) return false;
    setBusy(true);
    try {
      await act();
      haptic('success');
      if (done) showToast(done);
      return true;
    } catch (error) {
      haptic('error');
      showToast(error instanceof ApiError ? error.message : 'Щось пішло не так. Спробуйте ще раз.', 'error');
      return false;
    } finally {
      setBusy(false);
    }
  };
  return { busy, run };
}
