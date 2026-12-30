document.querySelectorAll('textarea.note-text').forEach((el) => {
    el.addEventListener('keydown', (e) => {
        if (e.key === 'Enter' && e.ctrlKey) {
            e.preventDefault()
            el.form.requestSubmit()
        }
    })
})

// Bluesky's limits, which the server enforces too.
const maxNoteImages = 4
const maxNoteImageBytes = 2_000_000

// Gives the file to upload for an image: a PNG that is small enough as it is,
// or else a JPEG shrunk to fit. Redrawing photos also applies their rotation
// and drops their metadata, such as where they were taken.
async function prepareNoteImage(file) {
    const bitmap = await createImageBitmap(file)
    if (file.type === 'image/png' && file.size <= maxNoteImageBytes) {
        return file
    }

    for (const maxSide of [2000, 1500, 1000]) {
        const scale = Math.min(1, maxSide / Math.max(bitmap.width, bitmap.height))
        const canvas = document.createElement('canvas')
        canvas.width = Math.max(1, Math.round(bitmap.width * scale))
        canvas.height = Math.max(1, Math.round(bitmap.height * scale))

        const context = canvas.getContext('2d')
        context.fillStyle = 'white'
        context.fillRect(0, 0, canvas.width, canvas.height)
        context.imageSmoothingQuality = 'high'
        context.drawImage(bitmap, 0, 0, canvas.width, canvas.height)

        const blob = await new Promise((resolve) => canvas.toBlob(resolve, 'image/jpeg', 0.9))
        if (blob && blob.size <= maxNoteImageBytes) {
            return new File([blob], file.name.replace(/\.[^.]*$/, '') + '.jpg', {type: 'image/jpeg'})
        }
    }
    throw new Error('too large')
}

async function postOrThrow(url, body) {
    const response = await fetch(url, {method: 'POST', body})
    const text = await response.text()
    if (!response.ok) {
        throw new Error(text.trim(), {cause: response.status})
    }
    return text
}

document.querySelectorAll('.note-image-input').forEach((input) => {
    const form = input.form
    const images = form.querySelector('.note-images')
    const status = form.querySelector('.note-image-status')
    const submit = form.querySelector('input[type=submit]')
    let uploading = false

    input.addEventListener('change', async () => {
        const files = [...input.files]
        const errors = []
        input.value = ''
        uploading = input.disabled = submit.disabled = true

        for (const file of files) {
            if (images.children.length >= maxNoteImages) {
                errors.push(`${file.name}: a note can only have ${maxNoteImages} images`)
                continue
            }
            status.textContent = `Uploading ${file.name}...`
            try {
                const body = new FormData()
                body.append('image', await prepareNoteImage(file))
                images.insertAdjacentHTML('beforeend', await postOrThrow('/notes/images', body))
            } catch (e) {
                errors.push(`${file.name}: ${e.message}`)
            }
        }

        uploading = input.disabled = submit.disabled = false
        status.textContent = errors.join('; ')
    })

    // Ctrl+Enter submits even when the button is disabled.
    form.addEventListener('submit', (e) => {
        if (uploading) {
            e.preventDefault()
        }
    })

    images.addEventListener('click', async (e) => {
        const button = e.target.closest('button')
        if (!button) {
            return
        }
        const image = button.closest('.note-image')
        const message = image.querySelector('.note-image-message')
        const url = `/notes/images/${image.dataset.id}`

        button.disabled = true
        try {
            if (button.matches('.note-image-remove')) {
                await postOrThrow(`${url}/delete`).catch((e) => {
                    // Already deleted or published, so only the form has it.
                    if (e.cause !== 404) {
                        throw e
                    }
                })
                image.remove()
            } else {
                const alt = image.querySelector('textarea')
                const before = alt.value
                message.textContent = 'Suggesting...'
                const note = form.querySelector('.note-text').value
                const suggestion = await postOrThrow(`${url}/suggest-alt`, new URLSearchParams({note}))
                // Keep anything typed while waiting.
                if (alt.value === before) {
                    alt.value = suggestion
                    message.textContent = ''
                } else {
                    message.textContent = 'Suggestion ignored, as the text was edited'
                }
            }
        } catch (e) {
            message.textContent = e.message
        } finally {
            button.disabled = false
        }
    })
})
