import { render } from 'preact';
import './styles.css';
import './design.css';
import './motion.css';
import './responsive.css';
import './fiber.css';
import { App } from './app';
import { applyDir } from './i18n';

applyDir();
render(<App />, document.getElementById('app')!);
