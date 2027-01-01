package com.lostb053.argus.ui.terminal

import android.content.Context
import android.text.InputType
import android.view.KeyEvent
import android.view.View
import android.view.inputmethod.BaseInputConnection
import android.view.inputmethod.EditorInfo
import android.view.inputmethod.InputConnection
import android.view.inputmethod.InputMethodManager

/** Invisible view that receives the soft keyboard's input and forwards it to the terminal. */
class TermInputView(context: Context) : View(context) {
    var onText: (String) -> Unit = {}
    var onKey: (keyCode: Int, event: KeyEvent) -> Boolean = { _, _ -> false }

    init {
        isFocusable = true
        isFocusableInTouchMode = true
    }

    fun showKeyboard() {
        requestFocus()
        val imm = context.getSystemService(Context.INPUT_METHOD_SERVICE) as InputMethodManager
        imm.showSoftInput(this, InputMethodManager.SHOW_IMPLICIT)
    }

    /** Nothing is left to type into once the terminal is out of sight. */
    override fun onDetachedFromWindow() {
        val imm = context.getSystemService(Context.INPUT_METHOD_SERVICE) as InputMethodManager
        imm.hideSoftInputFromWindow(windowToken, 0)
        super.onDetachedFromWindow()
    }

    override fun onCheckIsTextEditor() = true

    override fun onCreateInputConnection(outAttrs: EditorInfo): InputConnection {
        outAttrs.inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_VISIBLE_PASSWORD or
            InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS
        outAttrs.imeOptions = EditorInfo.IME_FLAG_NO_FULLSCREEN or EditorInfo.IME_FLAG_NO_EXTRACT_UI
        return object : BaseInputConnection(this, true) {
            private fun flush() {
                val e = editable ?: return
                if (e.isNotEmpty()) {
                    onText(e.toString())
                    e.clear()
                }
            }

            override fun commitText(text: CharSequence?, newCursorPosition: Int): Boolean {
                super.commitText(text, newCursorPosition)
                flush()
                return true
            }

            override fun finishComposingText(): Boolean {
                super.finishComposingText()
                flush()
                return true
            }

            override fun deleteSurroundingText(beforeLength: Int, afterLength: Int): Boolean {
                val e = editable
                if (e != null && e.isNotEmpty()) return super.deleteSurroundingText(beforeLength, afterLength)
                repeat(maxOf(1, beforeLength)) { onText("\u007f") }
                return true
            }

            override fun sendKeyEvent(event: KeyEvent): Boolean {
                if (event.action == KeyEvent.ACTION_DOWN) dispatchKey(event.keyCode, event)
                return true
            }
        }
    }

    override fun onKeyDown(keyCode: Int, event: KeyEvent): Boolean = if (keyCode == KeyEvent.KEYCODE_BACK) {
        super.onKeyDown(keyCode, event)
    } else {
        dispatchKey(keyCode, event)
        true
    }

    private fun dispatchKey(keyCode: Int, event: KeyEvent) {
        if (onKey(keyCode, event)) return
        when (keyCode) {
            KeyEvent.KEYCODE_DEL -> onText("\u007f")
            KeyEvent.KEYCODE_ENTER, KeyEvent.KEYCODE_NUMPAD_ENTER -> onText("\r")
            else -> {
                val c = event.getUnicodeChar(event.metaState)
                if (c != 0) onText(String(Character.toChars(c)))
            }
        }
    }
}
