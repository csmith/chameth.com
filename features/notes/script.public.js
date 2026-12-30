document.addEventListener('click', (e) => {
    const link = e.target.closest('.note-images a')
    if (!link || e.ctrlKey || e.metaKey || e.shiftKey || e.altKey) {
        return
    }
    e.preventDefault()

    // The image is a button in a dialog form, so using it closes the dialog.
    const dialog = document.createElement('dialog')
    dialog.classList.add('note-lightbox')
    dialog.innerHTML = '<form method="dialog"><button title="Close"><img></button></form>'

    const img = dialog.querySelector('img')
    img.src = link.href
    img.alt = link.querySelector('img').alt

    dialog.addEventListener('close', () => dialog.remove())
    document.body.append(dialog)
    dialog.showModal()
})
