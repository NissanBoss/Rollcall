const photos = [...document.querySelectorAll('.photos li')]
const tally = document.getElementById('tally')
const again = document.getElementById('again')
const verdict = [...tally.childNodes]
const pause = ms => new Promise(done => setTimeout(done, ms))

async function callRoll() {
  again.hidden = true
  photos.forEach(li => li.classList.add('waiting'))
  tally.textContent = 'Every photo seems to be there.'
  await pause(1400)
  let answered = 0
  for (const li of photos) {
    const fine = li.classList.contains('here')
    li.classList.add('called')
    await pause(fine ? 170 : 650)
    li.classList.remove('waiting', 'called')
    if (fine) answered++
    tally.textContent = `${answered} answered.`
    await pause(fine ? 90 : 900)
  }
  tally.replaceChildren(...verdict)
  again.hidden = false
}

if (!matchMedia('(prefers-reduced-motion: reduce)').matches) {
  again.addEventListener('click', callRoll)
  callRoll()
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
