const sheet = document.getElementById('sheet')
const roll = sheet.querySelector('.roll')
const photos = [...sheet.querySelectorAll('.photos li')]
const count = document.getElementById('count')
const again = document.getElementById('again')
const pause = ms => new Promise(done => setTimeout(done, ms))

const frame = document.createElement('span')
frame.className = 'frame'
roll.append(frame)

function moveTo(li) {
  const slot = li.querySelector('.slot')
  frame.style.width = slot.offsetWidth + 14 + 'px'
  frame.style.height = slot.offsetHeight + 14 + 'px'
  frame.style.transform = `translate(${slot.offsetLeft - 7}px, ${slot.offsetTop - 7}px)`
  frame.classList.remove('bad')
}

async function callRoll() {
  photos.forEach(li => li.classList.add('waiting'))
  count.textContent = '0 of 12 answered.'
  frame.style.transition = 'none'
  moveTo(photos[0])
  frame.offsetWidth
  frame.style.transition = ''
  sheet.classList.add('calling')
  await pause(1100)
  let answered = 0
  for (const li of photos) {
    const fine = li.classList.contains('here')
    moveTo(li)
    await pause(240)
    li.classList.remove('waiting')
    frame.classList.toggle('bad', !fine)
    if (fine) answered++
    count.textContent = `${answered} of 12 answered.`
    await pause(fine ? 130 : 800)
  }
  await pause(300)
  sheet.classList.remove('calling')
}

if (!matchMedia('(prefers-reduced-motion: reduce)').matches) {
  again.hidden = false
  again.addEventListener('click', callRoll)
  photos.forEach(li => li.classList.add('waiting'))
  sheet.classList.add('calling')
  new IntersectionObserver((seen, watcher) => {
    if (!seen.some(entry => entry.isIntersecting)) return
    watcher.disconnect()
    callRoll()
  }, { threshold: 0.4 }).observe(sheet)
}

const get = document.getElementById('get')
const latest = 'https://github.com/NissanBoss/Rollcall/releases/latest/download/'
if (navigator.userAgent.includes('Windows')) {
  get.href = latest + 'rollcall-windows.zip'
  get.textContent = 'Download for Windows'
} else if (navigator.userAgent.includes('Linux x86_64')) {
  get.href = latest + 'rollcall-linux.tar.gz'
  get.textContent = 'Download for Linux'
}

for (const code of document.querySelectorAll('.commands code')) {
  const button = document.createElement('button')
  button.type = 'button'
  button.className = 'copy'
  button.textContent = 'Copy'
  button.setAttribute('aria-label', 'Copy ' + code.textContent)
  button.addEventListener('click', async () => {
    await navigator.clipboard.writeText(code.textContent)
    button.textContent = 'Copied'
    setTimeout(() => { button.textContent = 'Copy' }, 1500)
  })
  code.after(button)
}
