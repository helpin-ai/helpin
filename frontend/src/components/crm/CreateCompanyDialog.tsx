import { useUnsavedChangesGuard } from '@/hooks/useUnsavedChangesGuard';
import { useState } from 'react';
import { useNavigate } from '@tanstack/react-router';
import { toast } from 'sonner';
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogFooter } from '@/components/ui/dialog';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Textarea } from '@/components/ui/textarea';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { useWorkspaceStore } from '@/stores/workspaceStore';
import { useCreateCompany } from '@/hooks/queries';
import { entityCreatedToastIcons, showEntityCreatedToast } from '@/components/ui/entity-created-toast';

interface CreateCompanyDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

const industryOptions = [
  'Technology',
  'Healthcare',
  'Finance',
  'Manufacturing',
  'Retail',
  'Education',
  'Real Estate',
  'Consulting',
  'Media',
  'Other',
];

export function CreateCompanyDialog({ open, onOpenChange }: CreateCompanyDialogProps) {
  const navigate = useNavigate();
  const { currentWorkspace } = useWorkspaceStore();
  const wsId = currentWorkspace?.id ?? '';
  const createCompany = useCreateCompany(wsId);

  const [name, setName] = useState('');
  const [domain, setDomain] = useState('');
  const [industry, setIndustry] = useState('');
  const [employeeCount, setEmployeeCount] = useState('');
  const [annualRevenue, setAnnualRevenue] = useState('');
  const [description, setDescription] = useState('');
  useUnsavedChangesGuard(open && (createCompany.isPending || Boolean(name || domain || industry || employeeCount || annualRevenue || description)), 'Save or discard your new company before refreshing.');

  const resetForm = () => {
    setName('');
    setDomain('');
    setIndustry('');
    setEmployeeCount('');
    setAnnualRevenue('');
    setDescription('');
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!name.trim()) return;

    try {
      const company = await createCompany.mutateAsync({
        workspace_id: wsId,
        name: name.trim(),
        domain: domain.trim() || undefined,
        industry: industry || undefined,
        employee_count: employeeCount ? parseInt(employeeCount) : undefined,
        annual_revenue: annualRevenue ? parseFloat(annualRevenue) : undefined,
        description: description.trim() || undefined,
      });
      showEntityCreatedToast({
        entityLabel: 'Company',
        title: company.name,
        tone: 'crm',
        icon: entityCreatedToastIcons.company,
        onOpen: currentWorkspace?.slug
          ? () => navigate({
              to: '/w/$slug/crm/companies/$companyId',
              params: { slug: currentWorkspace.slug, companyId: company.id },
            })
          : undefined,
      });
      onOpenChange(false);
      resetForm();
    } catch {
      toast.error('Failed to create company');
    }
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle creation>Create Company</DialogTitle>
        </DialogHeader>
        <form onSubmit={handleSubmit} className="space-y-4">
          <div className="space-y-2">
            <Label htmlFor="name">Company Name *</Label>
            <Input id="name" value={name} onChange={(e) => setName(e.target.value)} required />
          </div>
          <div className="space-y-2">
            <Label htmlFor="domain">Domain</Label>
            <Input id="domain" placeholder="example.com" value={domain} onChange={(e) => setDomain(e.target.value)} />
          </div>
          <div className="space-y-2">
            <Label>Industry</Label>
            <Select value={industry} onValueChange={setIndustry}>
              <SelectTrigger><SelectValue placeholder="Select industry" /></SelectTrigger>
              <SelectContent>
                {industryOptions.map((ind) => (
                  <SelectItem key={ind} value={ind}>{ind}</SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <div className="grid grid-cols-2 gap-4">
            <div className="space-y-2">
              <Label htmlFor="employeeCount">Employees</Label>
              <Input id="employeeCount" type="number" min="0" placeholder="0" value={employeeCount} onChange={(e) => setEmployeeCount(e.target.value)} />
            </div>
            <div className="space-y-2">
              <Label htmlFor="annualRevenue">Annual Revenue</Label>
              <Input id="annualRevenue" type="number" min="0" step="0.01" placeholder="$0" value={annualRevenue} onChange={(e) => setAnnualRevenue(e.target.value)} />
            </div>
          </div>
          <div className="space-y-2">
            <Label htmlFor="description">Description</Label>
            <Textarea id="description" value={description} onChange={(e) => setDescription(e.target.value)} rows={3} placeholder="Brief description of the company..." />
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>Cancel</Button>
            <Button type="submit" disabled={createCompany.isPending || !name.trim()}>
              {createCompany.isPending ? 'Creating...' : 'Create'}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
