import { Sheet, SheetContent, SheetTitle } from '@/components/ui/sheet'
import { ContactDetailPage } from '@/pages/crm/ContactDetail'
import { useContactPanelStore } from '@desktop/lib/contactPanelStore'

/** Shows a CRM contact over the inbox, styled like the web app's deal panel. */
export function DesktopContactPanel() {
  const contactId = useContactPanelStore((state) => state.contactId)
  const close = useContactPanelStore((state) => state.close)

  return (
    <Sheet open={!!contactId} onOpenChange={(open) => { if (!open) close() }}>
      {/* The close button sits just outside the panel, over the dimmed inbox: inside, it covered the contact's header actions. */}
      <SheetContent
        side="right"
        className="h-dvh p-0 data-[side=right]:w-screen data-[side=right]:!max-w-none md:data-[side=right]:w-[80vw] md:data-[side=right]:!max-w-[1200px] [&>[data-slot=sheet-close]]:right-auto [&>[data-slot=sheet-close]]:-left-12"
      >
        <SheetTitle className="sr-only">Contact details</SheetTitle>
        <div className="h-full overflow-y-auto">
          {contactId ? <ContactDetailPage key={contactId} contactId={contactId} /> : null}
        </div>
      </SheetContent>
    </Sheet>
  )
}
