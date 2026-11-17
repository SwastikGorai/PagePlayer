import './site.js';

document.getElementById('pp-nf-path').textContent = location.pathname;

const wave = document.getElementById('pp-nf-wave');
for (let i = 0; i < 44; i++) {
  const bar = document.createElement('i');
  bar.style.setProperty('--h', `${18 + ((i * 37) % 71)}%`);
  bar.style.animationDelay = `${-((i * 53) % 190) / 100}s`;
  bar.style.animationDuration = `${1.1 + ((i * 29) % 9) / 10}s`;
  wave.append(bar);
}
