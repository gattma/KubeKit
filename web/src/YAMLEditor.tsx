import { useEffect, useRef } from "react";
import { Compartment, EditorState } from "@codemirror/state";
import {
  EditorView,
  keymap,
  lineNumbers,
  highlightActiveLine,
  drawSelection,
} from "@codemirror/view";
import {
  defaultKeymap,
  history,
  historyKeymap,
  indentWithTab,
} from "@codemirror/commands";
import {
  syntaxHighlighting,
  HighlightStyle,
  indentOnInput,
} from "@codemirror/language";
import { yaml } from "@codemirror/lang-yaml";
import { tags } from "@lezer/highlight";

const yamlHighlighting = HighlightStyle.define([
  { tag: tags.definition(tags.propertyName), color: "var(--accent-hover)" },
  { tag: tags.string, color: "var(--warning)" },
  { tag: [tags.keyword, tags.typeName, tags.labelName], color: "var(--unknown)" },
  { tag: [tags.comment, tags.meta], color: "var(--muted)" },
  { tag: tags.invalid, color: "var(--danger)" },
]);

type Props = {
  value: string;
  onChange?: (value: string) => void;
  readOnly?: boolean;
  label: string;
};
export function YAMLEditor({
  value,
  onChange,
  readOnly = false,
  label,
}: Props) {
  const host = useRef<HTMLDivElement>(null);
  const view = useRef<EditorView | null>(null);
  const callback = useRef(onChange);
  callback.current = onChange;
  const access = useRef(new Compartment());
  const attributes = useRef(new Compartment());
  useEffect(() => {
    const editor = new EditorView({
      parent: host.current!,
      state: EditorState.create({
        doc: value,
        extensions: [
          EditorView.cspNonce.of(
            document.querySelector<HTMLMetaElement>('meta[name="csp-nonce"]')
              ?.content || "",
          ),
          lineNumbers(),
          drawSelection(),
          highlightActiveLine(),
          yaml(),
          indentOnInput(),
          syntaxHighlighting(yamlHighlighting),
          history(),
          keymap.of([...defaultKeymap, ...historyKeymap, indentWithTab]),
          access.current.of([
            EditorState.readOnly.of(readOnly),
            EditorView.editable.of(!readOnly),
          ]),
          attributes.current.of(
            EditorView.contentAttributes.of({
              contenteditable: readOnly ? "false" : "plaintext-only",
              "aria-label": label,
              "aria-readonly": String(readOnly),
              "aria-multiline": "true",
              role: "textbox",
              spellcheck: "false",
              autocorrect: "off",
              autocapitalize: "off",
            }),
          ),
          // Insert plain text through a transaction so browsers do not copy
          // syntax colors into inline styles during contenteditable replacement.
          EditorView.domEventHandlers({
            beforeinput(event, editor) {
              if (
                event.inputType !== "insertText" ||
                event.data === null ||
                event.isComposing ||
                editor.state.readOnly
              )
                return false;
              editor.dispatch(editor.state.replaceSelection(event.data), {
                scrollIntoView: true,
                userEvent: "input.type",
              });
              event.preventDefault();
              return true;
            },
          }),
          EditorView.updateListener.of((update) => {
            if (update.docChanged)
              callback.current?.(update.state.doc.toString());
          }),
        ],
      }),
    });
    view.current = editor;
    // Tab leaves the editor; Escape then Tab also works after opting into indentation.
    editor.setTabFocusMode(true);
    return () => {
      view.current = null;
      editor.destroy();
    };
  }, []);
  useEffect(() => {
    const editor = view.current;
    if (editor && editor.state.doc.toString() !== value)
      editor.dispatch({
        changes: { from: 0, to: editor.state.doc.length, insert: value },
      });
  }, [value]);
  useEffect(() => {
    view.current?.dispatch({
      effects: [
        access.current.reconfigure([
          EditorState.readOnly.of(readOnly),
          EditorView.editable.of(!readOnly),
        ]),
        attributes.current.reconfigure(
          EditorView.contentAttributes.of({
            contenteditable: readOnly ? "false" : "plaintext-only",
            "aria-label": label,
            "aria-readonly": String(readOnly),
            "aria-multiline": "true",
            role: "textbox",
            spellcheck: "false",
            autocorrect: "off",
            autocapitalize: "off",
          }),
        ),
      ],
    });
  }, [readOnly, label]);
  return <div className="yaml-editor" ref={host} />;
}
