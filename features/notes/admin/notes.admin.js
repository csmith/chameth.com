document.querySelectorAll('textarea.note-text').forEach((el) => {
    el.addEventListener('keydown', (e) => {
        if (e.key === 'Enter' && e.ctrlKey) {
            e.preventDefault()
            el.form.requestSubmit()
        }
    })
})
