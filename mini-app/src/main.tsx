import { domAnimation, LazyMotion, MotionConfig } from 'motion/react';
import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { App } from './App';
import { Toast } from './components/ui';
import './styles/main.css';
import { startTelegram } from './utils/telegram';

startTelegram();

const root = document.getElementById('root');
if (root) {
  createRoot(root).render(
    <StrictMode>
      <LazyMotion features={domAnimation} strict>
        <MotionConfig reducedMotion="user">
          <App />
          <Toast />
        </MotionConfig>
      </LazyMotion>
    </StrictMode>,
  );
}
