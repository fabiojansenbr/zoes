// WebKit keeps a video opened by itself at least 700px wide on a Mac, cropped in a narrower page. That rule is !important in
// a shadow tree, so no page style beats it. Its iPad rule is the same but fits a narrow page.
if (document.contentType.startsWith('video/')) {
    new MutationObserver(() => document.querySelector('.media-document.video.mac')?.classList.replace('mac', 'ipad'))
        .observe(document, {subtree: true, attributeFilter: ['class']});
}
